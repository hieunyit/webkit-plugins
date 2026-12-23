package main

import (
	"context"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	prSetChildSubreaper = 36 // PR_SET_CHILD_SUBREAPER
	reapSweepInterval   = 5 * time.Second
)

// becomeSubreaper makes the runner the adopter of every descendant whose
// parent exits, whether or not it is PID 1 (in a container it is, under
// systemd it is not). Orphans that escaped the task's process group, for
// example by calling setsid, then become the runner's children and must be
// reaped here or they stay zombies.
func becomeSubreaper() error {
	_, _, errno := syscall.Syscall6(syscall.SYS_PRCTL, prSetChildSubreaper, 1, 0, 0, 0, 0)
	if errno != 0 {
		return errno
	}
	return nil
}

// reaper reaps adopted orphans without ever consuming the exit status of a
// child that os/exec is waiting for. A plain wait4(-1) would race with
// cmd.Wait and make it fail with ECHILD, so only zombie children that are not
// tracked are collected, each by its own pid.
type reaper struct {
	mu      sync.Mutex
	tracked map[int]struct{}
	onReap  func(pid int) // test hook
}

var orphans = &reaper{tracked: map[int]struct{}{}}

// start launches cmd and registers its pid atomically with respect to sweeps,
// so a child that exits instantly cannot be reaped before it is tracked.
func (g *reaper) start(cmd *exec.Cmd) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := cmd.Start(); err != nil {
		return err
	}
	g.tracked[cmd.Process.Pid] = struct{}{}
	return nil
}

// release stops tracking a pid once its owner has waited for it.
func (g *reaper) release(pid int) {
	g.mu.Lock()
	delete(g.tracked, pid)
	g.mu.Unlock()
}

// run sweeps on SIGCHLD, which Linux coalesces, and on a slow timer as a
// safety net, until ctx ends.
func (g *reaper) run(ctx context.Context) {
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGCHLD)
	defer signal.Stop(signals)
	ticker := time.NewTicker(reapSweepInterval)
	defer ticker.Stop()
	for {
		g.sweep()
		select {
		case <-ctx.Done():
			return
		case <-signals:
		case <-ticker.C:
		}
	}
}

func (g *reaper) sweep() {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, pid := range zombieChildren() {
		if _, mine := g.tracked[pid]; mine {
			continue
		}
		var status syscall.WaitStatus
		if reaped, err := syscall.Wait4(pid, &status, syscall.WNOHANG, nil); err == nil && reaped == pid {
			log.Printf("reaped orphaned process %d (%v)", pid, status)
			if g.onReap != nil {
				g.onReap(pid)
			}
		}
	}
}

// zombieChildren lists the runner's own children that have exited.
func zombieChildren() []int {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	self := os.Getpid()
	var zombies []int
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		data, err := os.ReadFile("/proc/" + entry.Name() + "/stat")
		if err != nil {
			continue
		}
		// pid (comm) state ppid ...; comm may contain spaces and parentheses.
		text := string(data)
		fields := strings.Fields(text[strings.LastIndexByte(text, ')')+1:])
		if len(fields) > 1 && fields[0] == "Z" && fields[1] == strconv.Itoa(self) {
			zombies = append(zombies, pid)
		}
	}
	return zombies
}
