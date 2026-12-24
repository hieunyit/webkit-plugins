package main

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func TestSubreaperReapsOrphanWithoutStealingTrackedChild(t *testing.T) {
	if err := becomeSubreaper(); err != nil {
		t.Skipf("prctl(PR_SET_CHILD_SUBREAPER) is not permitted here: %v", err)
	}
	if _, err := os.Stat("/proc/self/stat"); err != nil {
		t.Skip("procfs is required to find zombie children")
	}
	// The subreaper attribute is process-wide: while it is set, orphans of other tests (killed task grandchildren) are
	// adopted by this test process. It is cleared at the end so later tests leave their orphans to init, and the hook
	// below never blocks the sweep (it runs under the reaper's lock): only the grandchild of this test is reported.
	t.Cleanup(func() { _, _, _ = syscall.Syscall6(syscall.SYS_PRCTL, prSetChildSubreaper, 0, 0, 0, 0, 0) })
	reaped := make(chan int, 1)
	var want atomic.Int64
	group := &reaper{tracked: map[int]struct{}{}, onReap: func(pid int) {
		if int64(pid) == want.Load() {
			select {
			case reaped <- pid:
			default:
			}
		}
	}}
	go group.run(t.Context())

	fifo := filepath.Join(t.TempDir(), "gate")
	if err := syscall.Mkfifo(fifo, 0600); err != nil {
		t.Fatal(err)
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	// The direct child exits 7 at once; its grandchild reports its pid, then
	// blocks on the fifo, so it is orphaned (adopted by this process) before
	// it exits.
	cmd := exec.Command("/bin/sh", "-c", `sh -c 'echo $$; read gate < "$1"' sh "$1" & exit 7`, "sh", fifo)
	cmd.Stdout = writer
	if err := group.start(cmd); err != nil {
		t.Fatal(err)
	}
	_ = writer.Close()
	line, err := bufio.NewReader(reader).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	grandchild, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		t.Fatal(err)
	}

	// The tracked direct child must still deliver its own exit status although
	// SIGCHLD triggered sweeps while it was a zombie.
	err = cmd.Wait()
	group.release(cmd.Process.Pid)
	if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 7 {
		t.Fatalf("reaper stole or corrupted the tracked child's status: %v", err)
	}

	want.Store(int64(grandchild))
	gate, err := os.OpenFile(fifo, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_ = gate.Close() // releases the grandchild
	timeout := time.After(10 * time.Second)
	select {
	case <-reaped:
	case <-timeout:
		t.Fatal("orphaned grandchild was never reaped")
	}
	if _, err := os.Stat("/proc/" + strconv.Itoa(grandchild)); !os.IsNotExist(err) {
		t.Fatalf("orphan %d is still present as a zombie", grandchild)
	}
}
