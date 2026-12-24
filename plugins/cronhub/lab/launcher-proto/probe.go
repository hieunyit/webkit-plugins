// LAB-ONLY PROTOTYPE. NOT PRODUCT CODE.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	godbus "github.com/godbus/dbus/v5"
	"os"
	"strconv"
	"strings"
	"time"

	sd "github.com/coreos/go-systemd/v22/dbus"
)

// busProbe tries StartTransientUnit on the system bus and returns the outcome text.
func busProbe() string { return busProbeWith(nil) }

func dialAt(path string, hello bool) func() (*godbus.Conn, error) {
	return func() (*godbus.Conn, error) {
		c, err := godbus.Dial("unix:path=" + path)
		if err != nil {
			return nil, err
		}
		if err := c.Auth([]godbus.Auth{godbus.AuthExternal(strconv.Itoa(os.Getuid()))}); err != nil {
			c.Close()
			return nil, err
		}
		if hello {
			if err := c.Hello(); err != nil {
				c.Close()
				return nil, err
			}
		}
		return c, nil
	}
}

// busProbeAll tries every route a root process with a restricted capability set could take to the manager.
func busProbeAll() map[string]string {
	return map[string]string{
		"system-bus":                 busProbeWith(dialAt("/run/dbus/system_bus_socket", true)),
		"systemd-private-socket":     busProbeWith(dialAt("/run/systemd/private", false)),
		"via-proc-1-root-system-bus": busProbeWith(dialAt("/proc/1/root/run/dbus/system_bus_socket", true)),
		"via-proc-1-root-private":    busProbeWith(dialAt("/proc/1/root/run/systemd/private", false)),
	}
}

func busProbeWith(dial func() (*godbus.Conn, error)) string {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var conn *sd.Conn
	var err error
	if dial == nil {
		conn, err = sd.NewSystemConnectionContext(ctx)
	} else {
		conn, err = sd.NewConnection(dial)
	}
	if err != nil {
		return "connect-error: " + err.Error()
	}
	defer conn.Close()
	name := "lab-bus-probe-" + randUUID()[:8] + ".service"
	ch := make(chan string, 1)
	_, err = conn.StartTransientUnitContext(ctx, name, "fail", namedToProps([]namedProp{
		{"Description", "lab bus probe"},
		{"ExecStart", []execStartEntry{{Path: "/bin/true", Args: []string{"/bin/true"}}}},
	}), ch)
	if err != nil {
		return "DENIED: " + err.Error()
	}
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
	}
	return "ALLOWED"
}

func cmdBusProbe(args []string) int {
	if len(args) > 0 && args[0] == "all" {
		b, _ := json.Marshal(busProbeAll())
		fmt.Println(string(b))
		return 0
	}
	fmt.Println(busProbe())
	return 0
}

// cmdPropsProbe starts a throwaway transient unit once per ADR property (each alone) and then with the full
// sets, reporting whether the manager accepted it. Run as full root (this is a manager-acceptance test).
func cmdPropsProbe(args []string) int {
	fs := flag.NewFlagSet("props-probe", flag.ExitOnError)
	rwDir := fs.String("rw", "/srv/lab-work", "")
	fs.Parse(args)
	ctx := context.Background()
	conn, err := sd.NewSystemConnectionContext(ctx)
	if err != nil {
		fmt.Println(`{"error":"` + err.Error() + `"}`)
		return 1
	}
	defer conn.Close()
	v, _ := conn.GetManagerProperty("Version")
	ver := parseVersion(v)

	run := func(name string, props []namedProp) map[string]any {
		unit := "lab-probe-" + name + ".service"
		ch := make(chan string, 1)
		all := append([]namedProp{{"Description", "lab probe"}, {"ExecStart", []execStartEntry{{Path: "/bin/sleep", Args: []string{"/bin/sleep", "30"}}}}}, props...)
		_, err := conn.StartTransientUnitContext(ctx, unit, "fail", namedToProps(all), ch)
		r := map[string]any{"name": name}
		if err != nil {
			r["accepted"] = false
			r["error"] = err.Error()
			return r
		}
		select {
		case res := <-ch:
			r["accepted"] = res == "done"
			r["job"] = res
		case <-time.After(10 * time.Second):
			r["accepted"] = false
			r["job"] = "timeout"
		}
		time.Sleep(200 * time.Millisecond)
		if props2, err := conn.GetUnitPropertiesContext(ctx, unit); err == nil {
			r["active"] = props2["ActiveState"]
		}
		chs := make(chan string, 1)
		if _, err := conn.StopUnitContext(ctx, unit, "replace", chs); err == nil {
			select {
			case <-chs:
			case <-time.After(10 * time.Second):
			}
		}
		return r
	}

	os.MkdirAll(*rwDir, 0o777)
	// anchor for BindsTo/After
	anchor := "lab-probe-anchor.service"
	ach := make(chan string, 1)
	conn.StartTransientUnitContext(ctx, anchor, "fail", namedToProps([]namedProp{
		{"ExecStart", []execStartEntry{{Path: "/bin/sleep", Args: []string{"/bin/sleep", "600"}}}}}), ach)
	<-ach
	defer func() {
		c := make(chan string, 1)
		conn.StopUnitContext(ctx, anchor, "replace", c)
		<-c
	}()

	nonRoot := taskParams{unit: "x", attempt: randUUID(), runnerSvc: anchor, helper: "/bin/sleep", execSock: "30",
		runtime: 120 * time.Second, uid: 1000, gid: 1000, rw: []string{*rwDir}, memMax: 256 << 20, tasksMax: 64, sdVersion: ver, v1: !hasUnified()}
	// also exercise the v1 legacy property regardless of host mode
	var results []map[string]any
	seen := map[string]bool{}
	props := taskProperties(nonRoot)
	props = append(props, namedProp{"MemoryLimit", uint64(256 << 20)}, namedProp{"Type", "simple"}, namedProp{"OOMPolicy", "continue"})
	if ver >= 240 {
		props = append(props, namedProp{"Type", "exec"})
	}
	for i, p := range props {
		if p.Name == "ExecStart" || p.Name == "Description" {
			continue
		}
		key := fmt.Sprintf("%s=%v", p.Name, p.Value)
		if seen[key] {
			continue
		}
		seen[key] = true
		results = append(results, run(fmt.Sprintf("p%02d-%s", i, strings.ToLower(p.Name)), []namedProp{p}))
		results[len(results)-1]["value"] = fmt.Sprintf("%v", p.Value)
		results[len(results)-1]["property"] = p.Name
	}
	rootP := nonRoot
	rootP.root = true
	var rprops []namedProp
	for _, p := range taskProperties(rootP) {
		if p.Name != "ExecStart" && p.Name != "Description" {
			rprops = append(rprops, p)
		}
	}
	var nprops []namedProp
	for _, p := range taskProperties(nonRoot) {
		if p.Name != "ExecStart" && p.Name != "Description" {
			nprops = append(nprops, p)
		}
	}
	combined := []map[string]any{run("combined-nonroot", nprops), run("combined-root", rprops)}
	out := map[string]any{"systemd_version": ver, "version_raw": v, "properties": results, "combined": combined}
	b, _ := json.MarshalIndent(out, "", " ")
	fmt.Println(string(b))
	return 0
}
