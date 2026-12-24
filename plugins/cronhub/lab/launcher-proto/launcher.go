// LAB-ONLY PROTOTYPE. NOT PRODUCT CODE.
//
// The launcher: a root service on a unix socket that authenticates its caller and starts/stops/kills/lists
// cronhub-task-<uuid>.service transient units over D-Bus (design D10, managed-scripts.md section 4.4).
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/user"
	"strconv"
	"strings"
	"syscall"
	"time"

	sd "github.com/coreos/go-systemd/v22/dbus"
	godbus "github.com/godbus/dbus/v5"
)

const (
	taskPrefix = "cronhub-task-"
	maxReq     = 4096
)

// ---- trimmed runner.json (lab) -------------------------------------------------------------------------

type runnerConfig struct {
	Execution struct {
		ManagedScripts bool `json:"managed_scripts"`
		MaxRunSeconds  int  `json:"max_run_seconds"`
		Limits         struct {
			MemoryMaxBytes uint64 `json:"memory_max_bytes"`
			TasksMax       uint64 `json:"tasks_max"`
		} `json:"limits"`
	} `json:"execution"`
	Accounts map[string]struct {
		User           string   `json:"user"`
		ReadWritePaths []string `json:"read_write_paths"`
	} `json:"accounts"`
	AllowRoot *struct {
		JobIDs []string `json:"job_ids"`
	} `json:"allow_root"`
}

// loadConfig applies the "trusted file" rules: regular file, owned by root, not group/world writable.
func loadConfig(path string) (*runnerConfig, error) {
	var st syscall.Stat_t
	if err := syscall.Lstat(path, &st); err != nil {
		return nil, err
	}
	if st.Mode&syscall.S_IFMT != syscall.S_IFREG || st.Uid != 0 || st.Mode&0o022 != 0 {
		return nil, fmt.Errorf("%s fails the trusted-file rules", path)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c runnerConfig
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, err
	}
	return &c, nil
}

// ---- launcher -------------------------------------------------------------------------------------------

type launcher struct {
	sock, configPath, denyDir, runnerCgroup, runnerUnit string
	helperBin, execSock                                 string
	noPidfd                                             bool
	delay                                               time.Duration
	// lab-only knobs, never part of the design
	labHelperExtra  []string
	labExec         string
	labNoBindsTo    bool
	labOOMContinue  bool
	labRuntimeExtra int // replaces the +60 s of RuntimeMaxSec
	labMinDeadline  int // replaces the 60 s lower bound
	sockMode        os.FileMode
}

func cmdLauncher(args []string) int {
	fs := flag.NewFlagSet("launcher", flag.ExitOnError)
	l := &launcher{}
	var extra string
	var mode string
	fs.StringVar(&l.sock, "sock", "/run/cronhub-task-launcher.sock", "listen path (ignored under socket activation)")
	fs.StringVar(&mode, "sock-mode", "0600", "socket mode")
	fs.StringVar(&l.configPath, "config", "/etc/webkit-runner/runner.json", "")
	fs.StringVar(&l.denyDir, "deny-dir", "/etc/webkit-runner", "")
	fs.StringVar(&l.runnerCgroup, "runner-cgroup", "/system.slice/webkit-runner.service", "")
	fs.StringVar(&l.runnerUnit, "runner-unit", "webkit-runner.service", "")
	fs.StringVar(&l.helperBin, "helper", "/opt/lab/launcher-proto", "")
	fs.StringVar(&l.execSock, "exec-sock", "/run/webkit-runner/exec.sock", "")
	fs.BoolVar(&l.noPidfd, "no-pidfd", false, "force the /proc double-read path")
	fs.DurationVar(&l.delay, "lab-delay", 0, "LAB: sleep between accept and peer check")
	fs.StringVar(&extra, "lab-helper-extra", "", "LAB: extra helper args (space separated)")
	fs.StringVar(&l.labExec, "lab-exec", "", "LAB: replace the helper ExecStart with this command line (space separated)")
	fs.BoolVar(&l.labNoBindsTo, "lab-no-bindsto", false, "LAB: omit BindsTo=/After= to emulate systemd not stopping the task on runner death")
	fs.BoolVar(&l.labOOMContinue, "lab-oom-continue", false, "LAB: set OOMPolicy=continue (systemd >= 243) so the helper survives an OOM kill of the script")
	fs.IntVar(&l.labRuntimeExtra, "lab-runtime-extra", 60, "LAB: seconds added to the deadline for RuntimeMaxSec")
	fs.IntVar(&l.labMinDeadline, "lab-min-deadline", 60, "LAB: minimum deadline_seconds")
	fs.Parse(args)
	if extra != "" {
		l.labHelperExtra = strings.Fields(extra)
	}
	m, _ := strconv.ParseUint(mode, 8, 32)
	l.sockMode = os.FileMode(m)

	var ln *net.UnixListener
	if os.Getenv("LISTEN_PID") == strconv.Itoa(os.Getpid()) && os.Getenv("LISTEN_FDS") == "1" {
		f := os.NewFile(3, "listen")
		fl, err := net.FileListener(f)
		if err != nil {
			logf("socket activation: %v", err)
			return 1
		}
		ln = fl.(*net.UnixListener)
		logf("launcher: socket-activated, pidfd=%v", !l.noPidfd)
	} else {
		os.Remove(l.sock)
		var err error
		ln, err = net.ListenUnix("unix", &net.UnixAddr{Name: l.sock, Net: "unix"})
		if err != nil {
			logf("listen: %v", err)
			return 1
		}
		os.Chmod(l.sock, l.sockMode)
		logf("launcher: listening on %s mode %v pidfd=%v runner-cgroup=%s", l.sock, l.sockMode, !l.noPidfd, l.runnerCgroup)
	}
	for {
		c, err := ln.AcceptUnix()
		if err != nil {
			logf("accept: %v", err)
			return 1
		}
		go l.serve(c)
	}
}

func (l *launcher) reply(c net.Conn, r LauncherResp) {
	b, _ := json.Marshal(r)
	c.Write(append(b, '\n'))
}

func (l *launcher) serve(c *net.UnixConn) {
	defer c.Close()
	c.SetDeadline(time.Now().Add(60 * time.Second))
	if l.delay > 0 {
		time.Sleep(l.delay)
	}
	p, recheck, err := authenticate(c, !l.noPidfd)
	if err == nil && p.CgPath != l.runnerCgroup {
		err = fmt.Errorf("peer cgroup %q (%s line) is not %q", p.CgPath, p.Mode, l.runnerCgroup)
	}
	if err != nil {
		logf(`launcher REFUSED peer pid=%d uid=%d: %v`, p.PID, p.UID, err)
		l.reply(c, LauncherResp{Error: "peer_refused"})
		return
	}
	logf("launcher peer ok pid=%d uid=%d cgroup=%s line=%s via_pidfd=%v", p.PID, p.UID, p.CgPath, p.Mode, p.ViaPidfd)
	raw, err := io.ReadAll(io.LimitReader(c, maxReq+1))
	if err != nil || len(raw) > maxReq {
		logf("launcher REFUSED request: oversized or unreadable (%d bytes)", len(raw))
		l.reply(c, LauncherResp{Error: "request_too_large"})
		return
	}
	if recheck != nil {
		if pth, err := recheck(); err != nil || pth != l.runnerCgroup {
			logf("launcher REFUSED peer pid=%d: cgroup changed or unreadable on second read (%q, %v)", p.PID, pth, err)
			l.reply(c, LauncherResp{Error: "peer_refused"})
			return
		}
	}
	var req LauncherReq
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || dec.More() {
		logf("launcher REFUSED malformed request: %v", err)
		l.reply(c, LauncherResp{Error: "malformed"})
		return
	}
	if req.V != 1 {
		logf("launcher REFUSED version %d", req.V)
		l.reply(c, LauncherResp{Error: "unsupported_version"})
		return
	}
	resp := l.dispatch(&req)
	logf(`launcher op=%s attempt=%s kind=%s job=%s account=%s ok=%v err=%q`, req.Op, req.AttemptID, req.Kind, req.JobID, req.Account, resp.OK, resp.Error)
	l.reply(c, resp)
}

func unitName(id string) string { return taskPrefix + id + ".service" }

func (l *launcher) dispatch(r *LauncherReq) LauncherResp {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	switch r.Op {
	case "start":
		return l.start(ctx, r)
	case "stop", "kill", "status":
		if !isUUID(r.AttemptID) {
			return LauncherResp{Error: "bad_attempt_id"}
		}
		conn, err := sd.NewSystemConnectionContext(ctx)
		if err != nil {
			return LauncherResp{Error: "bus: " + err.Error()}
		}
		defer conn.Close()
		switch r.Op {
		case "stop":
			return stopUnit(ctx, conn, unitName(r.AttemptID))
		case "kill":
			conn.KillUnitContext(ctx, unitName(r.AttemptID), int32(syscall.SIGKILL))
			return LauncherResp{OK: true, Unit: unitName(r.AttemptID)}
		default:
			return statusUnit(ctx, conn, unitName(r.AttemptID))
		}
	case "list":
		conn, err := sd.NewSystemConnectionContext(ctx)
		if err != nil {
			return LauncherResp{Error: "bus: " + err.Error()}
		}
		defer conn.Close()
		us, err := conn.ListUnitsContext(ctx)
		if err != nil {
			return LauncherResp{Error: err.Error()}
		}
		out := LauncherResp{OK: true, Units: []string{}}
		for _, u := range us {
			if strings.HasPrefix(u.Name, taskPrefix) && strings.HasSuffix(u.Name, ".service") && isUUID(strings.TrimSuffix(strings.TrimPrefix(u.Name, taskPrefix), ".service")) {
				out.Units = append(out.Units, u.Name)
			}
		}
		return out
	}
	return LauncherResp{Error: "unknown_op"}
}

func statusUnit(ctx context.Context, conn *sd.Conn, name string) LauncherResp {
	props, err := conn.GetUnitPropertiesContext(ctx, name)
	if err != nil {
		return LauncherResp{OK: true, Unit: name, Gone: true, Active: "inactive"}
	}
	out := LauncherResp{OK: true, Unit: name}
	out.Active, _ = props["ActiveState"].(string)
	out.Sub, _ = props["SubState"].(string)
	if sp, err := conn.GetUnitTypePropertiesContext(ctx, name, "Service"); err == nil {
		if v, ok := sp["ExecMainStatus"].(int32); ok {
			out.ExecMainStatus = v
		}
		if v, ok := sp["ExecMainCode"].(int32); ok {
			out.ExecMainCode = v
		}
		out.Result, _ = sp["Result"].(string)
	}
	return out
}

// stopUnit stops the unit, waits until inactive (30 s) and then falls back to SIGKILL.
func stopUnit(ctx context.Context, conn *sd.Conn, name string) LauncherResp {
	ch := make(chan string, 1)
	if _, err := conn.StopUnitContext(ctx, name, "replace", ch); err != nil {
		if strings.Contains(err.Error(), "not loaded") || strings.Contains(err.Error(), "NoSuchUnit") {
			return LauncherResp{OK: true, Unit: name, Gone: true}
		}
		return LauncherResp{Error: err.Error(), Unit: name}
	}
	select {
	case <-ch:
	case <-time.After(30 * time.Second):
	}
	deadline := time.Now().Add(30 * time.Second)
	killed := false
	for {
		props, err := conn.GetUnitPropertiesContext(ctx, name)
		if err != nil {
			return LauncherResp{OK: true, Unit: name, Gone: true, Result: map[bool]string{true: "killed", false: ""}[killed]}
		}
		st, _ := props["ActiveState"].(string)
		if st == "inactive" || st == "failed" {
			return LauncherResp{OK: true, Unit: name, Active: st}
		}
		if time.Now().After(deadline) {
			if killed {
				return LauncherResp{Error: "unit did not stop", Unit: name, Active: st}
			}
			conn.KillUnitContext(ctx, name, int32(syscall.SIGKILL))
			killed = true
			deadline = time.Now().Add(10 * time.Second)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// ---- start ----------------------------------------------------------------------------------------------

func (l *launcher) start(ctx context.Context, r *LauncherReq) LauncherResp {
	if !isUUID(r.AttemptID) || !isUUID(r.JobID) {
		return LauncherResp{Error: "bad_id"}
	}
	if r.Kind != "script" && r.Kind != "catalog" {
		return LauncherResp{Error: "bad_kind"}
	}
	cfg, err := loadConfig(l.configPath) // re-read on every request, nothing cached
	if err != nil {
		return LauncherResp{Error: "config: " + err.Error()}
	}
	if r.Kind == "script" {
		if _, err := os.Lstat(l.denyDir + "/deny-scripts"); err == nil {
			return LauncherResp{Error: "deny_scripts"}
		}
		if !cfg.Execution.ManagedScripts {
			return LauncherResp{Error: "managed_scripts_disabled"}
		}
	}
	maxRun := cfg.Execution.MaxRunSeconds
	if maxRun <= 0 {
		maxRun = 3600
	}
	if r.DeadlineSeconds < l.labMinDeadline || r.DeadlineSeconds > maxRun+60 {
		return LauncherResp{Error: "deadline_out_of_range"}
	}
	p := taskParams{
		unit:      unitName(r.AttemptID),
		attempt:   r.AttemptID,
		runnerSvc: l.runnerUnit,
		helper:    l.helperBin,
		execSock:  l.execSock,
		extra:     l.labHelperExtra,
		labExec:   strings.Fields(l.labExec),
		noBindsTo: l.labNoBindsTo,
		oomCont:   l.labOOMContinue,
		runtime:   time.Duration(r.DeadlineSeconds+l.labRuntimeExtra) * time.Second,
		memMax:    cfg.Execution.Limits.MemoryMaxBytes,
		tasksMax:  cfg.Execution.Limits.TasksMax,
	}
	if r.Account == "root" {
		if _, err := os.Lstat(l.denyDir + "/deny-root"); err == nil {
			return LauncherResp{Error: "deny_root"}
		}
		if cfg.AllowRoot == nil {
			return LauncherResp{Error: "root_not_allowed"}
		}
		if len(cfg.AllowRoot.JobIDs) > 0 {
			ok := false
			for _, j := range cfg.AllowRoot.JobIDs {
				ok = ok || j == r.JobID
			}
			if !ok {
				return LauncherResp{Error: "job_not_in_allow_root"}
			}
		}
		p.root = true
	} else {
		a, ok := cfg.Accounts[r.Account]
		if !ok {
			return LauncherResp{Error: "unknown_account"}
		}
		u, err := user.Lookup(a.User)
		if err != nil {
			return LauncherResp{Error: "unknown_user"}
		}
		uid, _ := strconv.Atoi(u.Uid)
		gid, _ := strconv.Atoi(u.Gid)
		if uid == 0 {
			return LauncherResp{Error: "account_is_root"}
		}
		p.uid, p.gid, p.rw = uid, gid, a.ReadWritePaths
	}
	conn, err := sd.NewSystemConnectionContext(ctx)
	if err != nil {
		return LauncherResp{Error: "bus: " + err.Error()}
	}
	defer conn.Close()
	v, _ := conn.GetManagerProperty("Version")
	p.sdVersion = parseVersion(v)
	p.v1 = !hasUnified()
	props := taskProperties(p)
	ch := make(chan string, 1)
	if _, err := conn.StartTransientUnitContext(ctx, p.unit, "fail", namedToProps(props), ch); err != nil {
		return LauncherResp{Error: "start: " + err.Error(), Unit: p.unit}
	}
	select {
	case res := <-ch:
		if res != "done" {
			return LauncherResp{Error: "job " + res, Unit: p.unit}
		}
	case <-time.After(20 * time.Second):
		return LauncherResp{Error: "job timeout", Unit: p.unit}
	}
	return LauncherResp{OK: true, Unit: p.unit}
}

func hasUnified() bool {
	_, err := os.Stat("/sys/fs/cgroup/cgroup.controllers")
	return err == nil
}

func parseVersion(s string) int {
	s = strings.Trim(s, `" `)
	n := 0
	for _, ch := range s {
		if ch < '0' || ch > '9' {
			break
		}
		n = n*10 + int(ch-'0')
	}
	return n
}

// ---- transient unit properties -----------------------------------------------------------------------

type taskParams struct {
	unit, attempt, runnerSvc, helper, execSock string
	extra, labExec                             []string
	noBindsTo                                  bool
	oomCont                                    bool
	runtime                                    time.Duration
	root                                       bool
	uid, gid                                   int
	rw                                         []string
	memMax, tasksMax                           uint64
	sdVersion                                  int
	v1                                         bool
}

type namedProp struct {
	Name  string
	Value any
}

const (
	capSetgid = 6
	capSetuid = 7
)

func namedToProps(ps []namedProp) []sd.Property {
	out := make([]sd.Property, 0, len(ps))
	for _, p := range ps {
		out = append(out, sd.Property{Name: p.Name, Value: godbus.MakeVariant(p.Value)})
	}
	return out
}

// taskProperties is the ADR property set. Each entry is individually probe-able (probe.go).
func taskProperties(p taskParams) []namedProp {
	args := []string{p.helper, "task-exec", "--attempt", p.attempt,
		"--uid", strconv.Itoa(p.uid), "--gid", strconv.Itoa(p.gid), "--sock", p.execSock}
	args = append(args, p.extra...)
	if len(p.labExec) > 0 {
		args = p.labExec
	}
	typ := "simple"
	if p.sdVersion >= 240 {
		typ = "exec"
	}
	ps := []namedProp{
		{"Description", "cronhub lab task " + p.attempt},
		{"Type", typ},
		{"After", []string{p.runnerSvc}},
		{"BindsTo", []string{p.runnerSvc}},
		{"CollectMode", "inactive-or-failed"},
		{"RuntimeMaxUSec", uint64(p.runtime / time.Microsecond)},
		{"KillMode", "control-group"},
		{"NoNewPrivileges", true},
		{"ProtectControlGroups", true},
	}
	if !p.root {
		ps = append(ps,
			namedProp{"CapabilityBoundingSet", uint64(1)<<capSetuid | uint64(1)<<capSetgid},
			namedProp{"ProtectSystem", "strict"},
			namedProp{"ProtectHome", "yes"},
			namedProp{"PrivateTmp", true},
			namedProp{"PrivateDevices", true},
			namedProp{"ProtectKernelTunables", true},
			namedProp{"ProtectKernelModules", true},
		)
		if len(p.rw) > 0 {
			ps = append(ps, namedProp{"ReadWritePaths", p.rw})
		}
	}
	if p.oomCont {
		ps = append(ps, namedProp{"OOMPolicy", "continue"})
	}
	if p.noBindsTo {
		var f []namedProp
		for _, x := range ps {
			if x.Name != "After" && x.Name != "BindsTo" {
				f = append(f, x)
			}
		}
		ps = f
	}
	if p.memMax > 0 {
		ps = append(ps, namedProp{"MemoryMax", p.memMax})
		if p.v1 {
			ps = append(ps, namedProp{"MemoryLimit", p.memMax})
		}
	}
	if p.tasksMax > 0 {
		ps = append(ps, namedProp{"TasksMax", p.tasksMax})
	}
	ps = append(ps, namedProp{"ExecStart", []execStartEntry{{Path: args[0], Args: args, UncleanIsFailure: false}}})
	return ps
}

type execStartEntry struct {
	Path             string
	Args             []string
	UncleanIsFailure bool
}
