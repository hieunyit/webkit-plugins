// LAB-ONLY PROTOTYPE. NOT PRODUCT CODE.
//
// runner-sim: stands in for webkit-runner inside webkit-runner.service (with the R1 hardening). It performs the
// startup sweep through the launcher, probes the bus for AccessDenied, hosts the exec socket and runs "jobs"
// dropped as JSON files into /var/lib/webkit-runner/jobs.
package main

import (
	"crypto/rand"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

type simJob struct {
	Name            string   `json:"name"`
	Script          string   `json:"script"`
	Interpreter     string   `json:"interpreter"`
	Flags           []string `json:"flags"`
	Account         string   `json:"account"`
	Kind            string   `json:"kind"`
	JobID           string   `json:"job_id"`
	DeadlineSeconds int      `json:"deadline_seconds"`
	KillAfterMS     int      `json:"kill_after_ms"`
	NoKill          bool     `json:"no_kill"`
	ForeignUID      *int     `json:"foreign_uid"`
}

type simResult struct {
	Name        string        `json:"name"`
	Attempt     string        `json:"attempt"`
	Unit        string        `json:"unit"`
	StartReply  *LauncherResp `json:"start_reply"`
	Status      *FinalStatus  `json:"final_status"`
	Output      string        `json:"output"`
	Outcome     string        `json:"outcome"`
	StopReply   *LauncherResp `json:"stop_reply,omitempty"`
	StatusReply *LauncherResp `json:"status_reply,omitempty"`
	Started     time.Time     `json:"started"`
	Ended       time.Time     `json:"ended"`
	DurationMS  int64         `json:"duration_ms"`
}

type sim struct {
	launcherSock string
	stateDir     string
	execSock     string
	noPidfd      bool
	mu           sync.Mutex
	pending      map[string]chan *net.UnixConn
	launcherOK   bool
}

func randUUID() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func callLauncher(sock string, raw []byte) (*LauncherResp, error) {
	c, err := net.DialTimeout("unix", sock, 3*time.Second)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(90 * time.Second))
	if _, err := c.Write(raw); err != nil {
		return nil, err
	}
	c.(*net.UnixConn).CloseWrite()
	b, err := io.ReadAll(c)
	if err != nil {
		return nil, err
	}
	var r LauncherResp
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("bad reply %q: %v", b, err)
	}
	return &r, nil
}

func (s *sim) call(r LauncherReq) (*LauncherResp, error) {
	b, _ := json.Marshal(r)
	return callLauncher(s.launcherSock, b)
}

func writeJSON(path string, v any) {
	b, _ := json.MarshalIndent(v, "", " ")
	tmp := path + ".tmp"
	os.WriteFile(tmp, b, 0o600)
	os.Rename(tmp, path)
}

// sweep: list cronhub-task-* units through the launcher and stop each, before any claim.
func (s *sim) sweep() error {
	t0 := time.Now()
	lr, err := s.call(LauncherReq{V: 1, Op: "list"})
	if err != nil {
		writeJSON(s.stateDir+"/sweep.json", map[string]any{"ok": false, "error": err.Error(), "at": t0})
		return err
	}
	if !lr.OK {
		writeJSON(s.stateDir+"/sweep.json", map[string]any{"ok": false, "error": lr.Error, "at": t0})
		return fmt.Errorf("list: %s", lr.Error)
	}
	var stopped []map[string]any
	for _, u := range lr.Units {
		id := strings.TrimSuffix(strings.TrimPrefix(u, taskPrefix), ".service")
		sr, err := s.call(LauncherReq{V: 1, Op: "stop", AttemptID: id})
		e := map[string]any{"unit": u, "reply": sr}
		if err != nil {
			e["error"] = err.Error()
		}
		stopped = append(stopped, e)
		if err != nil || !sr.OK {
			writeJSON(s.stateDir+"/sweep.json", map[string]any{"ok": false, "found": lr.Units, "stopped": stopped, "at": t0})
			return fmt.Errorf("stop %s failed", u)
		}
	}
	writeJSON(s.stateDir+"/sweep.json", map[string]any{"ok": true, "found": lr.Units, "stopped": stopped, "at": t0, "took_ms": time.Since(t0).Milliseconds()})
	return nil
}

func cmdRunnerSim(args []string) int {
	fs := flag.NewFlagSet("runner-sim", flag.ExitOnError)
	s := &sim{pending: map[string]chan *net.UnixConn{}}
	fs.StringVar(&s.launcherSock, "launcher", "/run/cronhub-task-launcher.sock", "")
	fs.StringVar(&s.stateDir, "state", "/var/lib/webkit-runner", "")
	fs.StringVar(&s.execSock, "exec-sock", "/run/webkit-runner/exec.sock", "")
	fs.BoolVar(&s.noPidfd, "no-pidfd", false, "")
	fs.Parse(args)
	os.MkdirAll(s.stateDir+"/jobs", 0o700)
	os.MkdirAll(s.stateDir+"/results", 0o700)

	// AccessDenied proof: the runner unit itself tries StartTransientUnit on the bus.
	writeJSON(s.stateDir+"/busprobe.json", map[string]any{"result": busProbe(), "routes": busProbeAll(), "at": time.Now()})

	os.Remove(s.execSock)
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: s.execSock, Net: "unix"})
	if err != nil {
		logf("runner-sim: exec socket: %v", err)
		return 1
	}
	os.Chmod(s.execSock, 0o600)
	go s.acceptLoop(ln)

	// startup sweep before any claim; retry until it succeeds (lab: every 3 s instead of 30 s)
	for {
		if err := s.sweep(); err != nil {
			s.launcherOK = false
			writeJSON(s.stateDir+"/state.json", map[string]any{"launcher": false, "error": err.Error(), "at": time.Now()})
			logf("runner-sim: sweep failed, launcher unavailable: %v", err)
			time.Sleep(3 * time.Second)
			continue
		}
		break
	}
	s.launcherOK = true
	writeJSON(s.stateDir+"/state.json", map[string]any{"launcher": true, "at": time.Now()})
	logf("runner-sim: sweep ok, claiming allowed")
	for {
		ents, _ := filepath.Glob(s.stateDir + "/jobs/*.json")
		for _, f := range ents {
			b, err := os.ReadFile(f)
			os.Rename(f, f+".taken")
			var j simJob
			if err != nil || json.Unmarshal(b, &j) != nil {
				continue
			}
			go s.runJob(j)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func (s *sim) acceptLoop(ln *net.UnixListener) {
	for {
		c, err := ln.AcceptUnix()
		if err != nil {
			return
		}
		go func() {
			p, recheck, err := authenticate(c, !s.noPidfd)
			var id string
			if err == nil {
				pth := p.CgPath
				if strings.HasPrefix(pth, "/system.slice/"+taskPrefix) && strings.HasSuffix(pth, ".service") {
					id = strings.TrimSuffix(strings.TrimPrefix(pth, "/system.slice/"+taskPrefix), ".service")
				}
				if !isUUID(id) {
					err = fmt.Errorf("cgroup %q (%s line) is not a task unit", pth, p.Mode)
				}
			}
			if err == nil {
				s.mu.Lock()
				ch, ok := s.pending[id]
				delete(s.pending, id) // once per attempt
				s.mu.Unlock()
				if !ok {
					err = fmt.Errorf("no pending attempt %s (or already used)", id)
				} else {
					if recheck != nil {
						if pth, e := recheck(); e != nil || pth != p.CgPath {
							err = fmt.Errorf("cgroup changed on second read")
						}
					}
					if err == nil {
						ch <- c
						return
					}
				}
			}
			logf("runner-sim exec-sock REFUSED peer pid=%d uid=%d: %v", p.PID, p.UID, err)
			c.Close()
		}()
	}
}

func sealedMemfd(content []byte) (int, error) {
	fd, err := unix.MemfdCreate("lab-script", unix.MFD_CLOEXEC|unix.MFD_ALLOW_SEALING)
	if err != nil {
		return -1, err
	}
	if _, err := unix.Write(fd, content); err != nil {
		return -1, err
	}
	if _, err := unix.FcntlInt(uintptr(fd), unix.F_ADD_SEALS, unix.F_SEAL_SHRINK|unix.F_SEAL_GROW|unix.F_SEAL_WRITE|unix.F_SEAL_SEAL); err != nil {
		return -1, err
	}
	return fd, nil
}

func (s *sim) runJob(j simJob) {
	res := &simResult{Name: j.Name, Attempt: randUUID(), Started: time.Now()}
	res.Unit = unitName(res.Attempt)
	defer func() {
		res.Ended = time.Now()
		res.DurationMS = res.Ended.Sub(res.Started).Milliseconds()
		writeJSON(s.stateDir+"/results/"+j.Name+".json", res)
	}()
	if !s.launcherOK {
		res.Outcome = "policy_denied:launcher_unavailable"
		return
	}
	if j.Kind == "" {
		j.Kind = "script"
	}
	if j.JobID == "" {
		j.JobID = randUUID()
	}
	if j.Interpreter == "" {
		j.Interpreter = "/bin/sh"
	}
	ch := make(chan *net.UnixConn, 1)
	s.mu.Lock()
	s.pending[res.Attempt] = ch
	s.mu.Unlock()
	sr, err := s.call(LauncherReq{V: 1, Op: "start", AttemptID: res.Attempt, Kind: j.Kind, JobID: j.JobID, Account: j.Account, DeadlineSeconds: j.DeadlineSeconds})
	res.StartReply = sr
	if err != nil || !sr.OK {
		res.Outcome = "start_refused"
		if err != nil {
			res.Outcome = "launcher_error:" + err.Error()
		}
		return
	}
	var conn *net.UnixConn
	select {
	case conn = <-ch:
	case <-time.After(15 * time.Second):
		res.Outcome = "helper_never_connected"
		return
	}
	defer conn.Close()
	mfd, err := sealedMemfd([]byte(j.Script))
	if err != nil {
		res.Outcome = "memfd:" + err.Error()
		return
	}
	pr, pw, _ := os.Pipe()
	spec := ExecSpec{Interpreter: j.Interpreter, Flags: j.Flags, Dir: "/", Env: []string{"PATH=/usr/local/bin:/usr/bin:/bin", "HOME=/nonexistent"}, Uid: j.ForeignUID}
	sb, _ := json.Marshal(spec)
	if err := sendWithFds(conn, sb, []int{mfd, int(pw.Fd())}); err != nil {
		res.Outcome = "send:" + err.Error()
		return
	}
	unix.Close(mfd)
	pw.Close()
	var out []byte
	outDone := make(chan struct{})
	go func() {
		out, _ = io.ReadAll(io.LimitReader(pr, 64<<10))
		io.Copy(io.Discard, pr)
		close(outDone)
	}()
	stCh := make(chan *FinalStatus, 1)
	go func() {
		b, err := io.ReadAll(conn)
		var st FinalStatus
		if err != nil || json.Unmarshal(b, &st) != nil {
			stCh <- nil
			return
		}
		stCh <- &st
	}()
	var killT <-chan time.Time
	if !j.NoKill {
		d := time.Duration(j.DeadlineSeconds) * time.Second
		if j.KillAfterMS > 0 {
			d = time.Duration(j.KillAfterMS) * time.Millisecond
		}
		killT = time.After(d)
	}
	var st *FinalStatus
	var stopT <-chan time.Time
wait:
	for {
		select {
		case st = <-stCh:
			break wait
		case <-killT:
			kb, _ := json.Marshal(KillMsg{Kill: true})
			conn.Write(kb)
			killT = nil
			stopT = time.After(10 * time.Second)
			res.Outcome = "kill_sent"
		case <-stopT:
			res.StopReply, _ = s.call(LauncherReq{V: 1, Op: "stop", AttemptID: res.Attempt})
			stopT = nil
		}
	}
	<-outDone
	res.Output = string(out)
	res.Status = st
	if st == nil {
		res.StatusReply, _ = s.call(LauncherReq{V: 1, Op: "status", AttemptID: res.Attempt})
		res.Outcome += "+unknown(no final status)"
	} else if res.Outcome == "" {
		res.Outcome = "finished"
	}
}
