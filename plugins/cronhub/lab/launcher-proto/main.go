// LAB-ONLY PROTOTYPE. NOT PRODUCT CODE. Never imported by the plugin; separate go.mod.
//
//	launcher-proto launcher | task-exec | runner-sim | client | exec-connect | bus-probe | props-probe | env
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"time"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: launcher-proto <subcommand>")
		os.Exit(2)
	}
	a := os.Args[2:]
	switch os.Args[1] {
	case "launcher":
		os.Exit(cmdLauncher(a))
	case "task-exec":
		os.Exit(cmdTaskExec(a))
	case "runner-sim":
		os.Exit(cmdRunnerSim(a))
	case "bus-probe":
		os.Exit(cmdBusProbe(a))
	case "props-probe":
		os.Exit(cmdPropsProbe(a))
	case "client":
		os.Exit(cmdClient(a))
	case "exec-connect":
		os.Exit(cmdExecConnect(a))
	case "env":
		b, _ := json.Marshal(map[string]any{"so_peerpidfd": kernelHasPeerPidfd(), "unified": hasUnified()})
		fmt.Println(string(b))
	default:
		fmt.Fprintln(os.Stderr, "unknown subcommand")
		os.Exit(2)
	}
}

// cmdClient sends one raw request to the launcher from whatever cgroup/uid it runs in.
func cmdClient(args []string) int {
	fs := flag.NewFlagSet("client", flag.ExitOnError)
	sock := fs.String("sock", "/run/cronhub-task-launcher.sock", "")
	raw := fs.String("raw", "", "raw request body")
	rawFile := fs.String("raw-file", "", "read the request body from a file")
	exitEarly := fs.Bool("exit-early", false, "write and exit without reading the reply (peer-exits-before-check test)")
	fs.Parse(args)
	body := []byte(*raw)
	if *rawFile != "" {
		body, _ = os.ReadFile(*rawFile)
	}
	c, err := net.DialTimeout("unix", *sock, 3*time.Second)
	if err != nil {
		fmt.Println("CONNECT-ERROR:", err)
		return 1
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(30 * time.Second))
	c.Write(body)
	if *exitEarly {
		return 0
	}
	c.(*net.UnixConn).CloseWrite()
	b, err := io.ReadAll(c)
	fmt.Printf("%s", b)
	if err != nil {
		fmt.Println("READ-ERROR:", err)
	}
	return 0
}

// cmdExecConnect: a foreign process connects to the runner's exec socket.
func cmdExecConnect(args []string) int {
	fs := flag.NewFlagSet("exec-connect", flag.ExitOnError)
	sock := fs.String("sock", "/run/webkit-runner/exec.sock", "")
	fs.Parse(args)
	c, err := net.DialTimeout("unix", *sock, 3*time.Second)
	if err != nil {
		fmt.Println("CONNECT-ERROR:", err)
		return 1
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	b, err := io.ReadAll(c)
	fmt.Printf("got %d bytes, err=%v (closed by runner without a request = refused)\n", len(b), err)
	return 0
}
