// LAB-ONLY PROTOTYPE. NOT PRODUCT CODE.
//
// task-exec: the ExecStart of a cronhub-task unit. Receives memfd + output pipe over the exec socket,
// drops to the uid/gid from its own arguments, forks the interpreter on /dev/fd/3, reports the status.
package main

import (
	"encoding/json"
	"flag"
	"net"
	"os"
	"os/exec"
	"syscall"
	"time"
)

func cmdTaskExec(args []string) int {
	fs := flag.NewFlagSet("task-exec", flag.ExitOnError)
	attempt := fs.String("attempt", "", "")
	uid := fs.Int("uid", -1, "")
	gid := fs.Int("gid", -1, "")
	sock := fs.String("sock", "/run/webkit-runner/exec.sock", "")
	noEOFKill := fs.Bool("no-eof-kill", false, "LAB: disable the EOF -> kill pgroup mechanism")
	fs.Parse(args)
	if !isUUID(*attempt) || *uid < 0 || *gid < 0 {
		logf("task-exec: bad arguments")
		return 2
	}
	conn, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: *sock, Net: "unix"})
	if err != nil {
		logf("task-exec: connect: %v", err)
		return 1
	}
	defer conn.Close()
	payload, fds, err := recvWithFds(conn, 2)
	if err != nil || len(fds) != 2 {
		logf("task-exec: request: %v fds=%d", err, len(fds))
		return 1
	}
	var spec ExecSpec // spec.Uid is deliberately ignored
	if err := json.Unmarshal(payload, &spec); err != nil {
		logf("task-exec: spec: %v", err)
		return 1
	}
	memfd := os.NewFile(uintptr(fds[0]), "script")
	pipeW := os.NewFile(uintptr(fds[1]), "out")
	devnull, _ := os.Open("/dev/null")

	if *uid != 0 || *gid != 0 {
		if err := syscall.Setgroups([]int{}); err != nil {
			return fail(conn, "setgroups: "+err.Error())
		}
		if err := syscall.Setgid(*gid); err != nil {
			return fail(conn, "setgid: "+err.Error())
		}
		if err := syscall.Setuid(*uid); err != nil {
			return fail(conn, "setuid: "+err.Error())
		}
	}
	syscall.Umask(0o077)

	cmd := exec.Command(spec.Interpreter, append(append([]string{}, spec.Flags...), "/dev/fd/3")...)
	cmd.ExtraFiles = []*os.File{memfd} // becomes fd 3
	cmd.Stdin, cmd.Stdout, cmd.Stderr = devnull, pipeW, pipeW
	cmd.Env = spec.Env
	cmd.Dir = spec.Dir
	if cmd.Dir == "" {
		cmd.Dir = "/"
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return fail(conn, "start: "+err.Error())
	}
	pipeW.Close()
	memfd.Close()
	pgid := cmd.Process.Pid
	killAll := func() { syscall.Kill(-pgid, syscall.SIGKILL) }

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	eof := make(chan struct{})
	go func() {
		buf := make([]byte, 256)
		for {
			n, err := conn.Read(buf)
			if err != nil {
				close(eof)
				return
			}
			var k KillMsg
			if json.Unmarshal(buf[:n], &k) == nil && k.Kill {
				logf("task-exec: kill message, SIGKILL to pgroup %d", pgid)
				killAll()
			}
		}
	}()
	select {
	case <-done:
	case <-eof:
		if *noEOFKill {
			logf("task-exec: EOF on exec socket, LAB: eof-kill disabled")
			<-done
			break
		}
		logf("task-exec: EOF on exec socket (runner gone), SIGKILL to pgroup %d", pgid)
		killAll()
		<-done
		return 1
	}
	st := FinalStatus{UID: syscall.Getuid()}
	if ps := cmd.ProcessState; ps != nil {
		if ws, ok := ps.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			st.Signal = ws.Signal().String()
			st.ExitCode = -1
		} else {
			st.ExitCode = ps.ExitCode()
		}
	}
	b, _ := json.Marshal(st)
	conn.Write(b)
	time.Sleep(50 * time.Millisecond)
	return 0
}

func fail(conn *net.UnixConn, msg string) int {
	b, _ := json.Marshal(FinalStatus{ExitCode: -1, Error: msg, UID: syscall.Getuid()})
	conn.Write(b)
	logf("task-exec: %s", msg)
	return 1
}
