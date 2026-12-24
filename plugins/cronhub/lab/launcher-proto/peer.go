// LAB-ONLY PROTOTYPE. NOT PRODUCT CODE.
package main

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

const soPeerPidfd = 77 // SO_PEERPIDFD, Linux >= 6.5

type peer struct {
	PID      int
	UID      uint32
	PidFD    int // -1 when SO_PEERPIDFD is unavailable or disabled
	CgPath   string
	Mode     string // "unified" (0:: line) or "v1" (name=systemd line)
	ViaPidfd bool
}

// cgroupLine implements the ADR parsing: the 0:: line when present (v2 and hybrid), else name=systemd (pure v1).
func cgroupLine(content string) (path, mode string, err error) {
	var v1 string
	var haveV1 bool
	for _, l := range strings.Split(strings.TrimSpace(content), "\n") {
		parts := strings.SplitN(l, ":", 3)
		if len(parts) != 3 {
			continue
		}
		if parts[0] == "0" && parts[1] == "" {
			return parts[2], "unified", nil
		}
		for _, c := range strings.Split(parts[1], ",") {
			if c == "name=systemd" {
				v1, haveV1 = parts[2], true
			}
		}
	}
	if haveV1 {
		return v1, "v1", nil
	}
	return "", "", fmt.Errorf("no 0:: or name=systemd line")
}

func readCgroup(pid int) (string, string, error) {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cgroup")
	if err != nil {
		return "", "", err
	}
	return cgroupLine(string(b))
}

func pidfdPid(pfd int) (int, error) {
	f, err := os.Open("/proc/self/fdinfo/" + strconv.Itoa(pfd))
	if err != nil {
		return 0, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), "Pid:"); ok {
			n, err := strconv.Atoi(strings.TrimSpace(v))
			if err != nil || n <= 0 {
				return 0, fmt.Errorf("peer process already exited (pidfd Pid=%q)", strings.TrimSpace(v))
			}
			return n, nil
		}
	}
	return 0, fmt.Errorf("no Pid in fdinfo")
}

func pidfdAlive(pfd int) bool {
	p := []unix.PollFd{{Fd: int32(pfd), Events: unix.POLLIN}}
	n, err := unix.Poll(p, 0)
	return err == nil && n == 0
}

// authenticate returns the peer (uid 0 required) with its cgroup path resolved, plus a re-check closure for
// the non-pidfd path ("read twice, before and after the request"). The caller compares CgPath.
func authenticate(c *net.UnixConn, usePidfd bool) (*peer, func() (string, error), error) {
	rc, err := c.SyscallConn()
	if err != nil {
		return nil, nil, err
	}
	var cred *unix.Ucred
	pfd := -1
	var e1 error
	if err := rc.Control(func(fd uintptr) {
		cred, e1 = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
		if e1 != nil {
			return
		}
		if usePidfd {
			if v, e := unix.GetsockoptInt(int(fd), unix.SOL_SOCKET, soPeerPidfd); e == nil {
				pfd = v
			}
		}
	}); err != nil {
		return nil, nil, err
	}
	if e1 != nil {
		return nil, nil, e1
	}
	p := &peer{PID: int(cred.Pid), UID: cred.Uid, PidFD: pfd}
	if cred.Uid != 0 {
		return p, nil, fmt.Errorf("peer uid %d is not 0", cred.Uid)
	}
	if pfd >= 0 {
		defer unix.Close(pfd)
		pid, err := pidfdPid(pfd)
		if err != nil {
			return p, nil, err
		}
		p.PID = pid
		path, mode, err := readCgroup(pid)
		if err != nil {
			return p, nil, err
		}
		if !pidfdAlive(pfd) {
			return p, nil, fmt.Errorf("peer exited while its cgroup was read")
		}
		p.CgPath, p.Mode, p.ViaPidfd = path, mode, true
		return p, nil, nil
	}
	path, mode, err := readCgroup(p.PID)
	if err != nil {
		return p, nil, err
	}
	p.CgPath, p.Mode = path, mode
	recheck := func() (string, error) {
		pth, _, err := readCgroup(p.PID)
		return pth, err
	}
	return p, recheck, nil
}

// kernelHasPeerPidfd reports whether SO_PEERPIDFD works on a unix socketpair.
func kernelHasPeerPidfd() bool {
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	if err != nil {
		return false
	}
	defer unix.Close(fds[0])
	defer unix.Close(fds[1])
	v, err := unix.GetsockoptInt(fds[0], unix.SOL_SOCKET, soPeerPidfd)
	if err != nil {
		return false
	}
	unix.Close(v)
	return true
}
