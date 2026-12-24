package main

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

// Caller authentication on the launcher socket and on the runner's exec socket (managed-scripts.md 4.4, T17): the peer
// must be uid 0 and its cgroup must be exactly the expected unit. The cgroup is read through SO_PEERPIDFD where the
// kernel offers it (Linux 6.5 and later), so a reused PID cannot pass; otherwise from /proc/<pid>/cgroup, and the
// caller reads it a second time after the request (recheck).

// soPeerPidfd is SO_PEERPIDFD (Linux 6.5).
const soPeerPidfd = 77

// cgroupOf returns the systemd cgroup path in the content of /proc/<pid>/cgroup: the "0::" line on cgroup v2 and
// hybrid hosts, otherwise the line of the name=systemd hierarchy (pure v1). Any other line is ignored; a missing line
// is an error. The comparison the callers make is an exact string match.
func cgroupOf(content string) (string, error) {
	var v1 string
	haveV1 := false
	for _, line := range strings.Split(content, "\n") {
		parts := strings.SplitN(line, ":", 3)
		if len(parts) != 3 {
			continue
		}
		if parts[0] == "0" && parts[1] == "" {
			return parts[2], nil
		}
		for _, c := range strings.Split(parts[1], ",") {
			if c == "name=systemd" {
				v1, haveV1 = parts[2], true
			}
		}
	}
	if haveV1 {
		return v1, nil
	}
	return "", errors.New("no 0:: or name=systemd line in the cgroup file")
}

func readCgroup(pid int) (string, error) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cgroup")
	if err != nil {
		return "", err
	}
	return cgroupOf(string(data))
}

// peerIdentify authenticates a connection's peer: it must be uid 0, and its systemd cgroup path is returned for the
// caller to compare exactly. When the cgroup was read without a pidfd, recheck reads it again: the caller calls it after
// the peer's request, so a PID that exited and was reused in between gives another answer (or none) and is refused.
type peerIdentify func(conn *net.UnixConn) (cgroup string, recheck func() (string, error), err error)

// identifyPeer is the production peerIdentify.
func identifyPeer(conn *net.UnixConn) (string, func() (string, error), error) {
	raw, err := conn.SyscallConn()
	if err != nil {
		return "", nil, err
	}
	var cred *syscall.Ucred
	pidfd := -1
	var credErr error
	if err := raw.Control(func(fd uintptr) {
		cred, credErr = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
		if credErr == nil {
			if v, err := syscall.GetsockoptInt(int(fd), syscall.SOL_SOCKET, soPeerPidfd); err == nil {
				pidfd = v
			}
		}
	}); err != nil {
		return "", nil, err
	}
	if credErr != nil {
		return "", nil, credErr
	}
	if pidfd >= 0 {
		defer syscall.Close(pidfd)
	}
	if cred.Uid != 0 {
		return "", nil, fmt.Errorf("peer uid %d is not 0", cred.Uid)
	}
	if pidfd >= 0 {
		pid, err := pidfdPID(pidfd)
		if err != nil {
			return "", nil, err
		}
		cgroup, err := readCgroup(pid)
		if err != nil {
			return "", nil, err
		}
		// The pidfd pins the process: if it is still alive after the read, the cgroup read was of the peer itself.
		if !pidfdAlive(pidfd) {
			return "", nil, errors.New("peer exited while its cgroup was read")
		}
		return cgroup, nil, nil
	}
	pid := int(cred.Pid)
	cgroup, err := readCgroup(pid)
	if err != nil {
		return "", nil, err
	}
	return cgroup, func() (string, error) { return readCgroup(pid) }, nil
}

// pidfdPID reads the PID a pidfd refers to from /proc/self/fdinfo.
func pidfdPID(fd int) (int, error) {
	f, err := os.Open("/proc/self/fdinfo/" + strconv.Itoa(fd))
	if err != nil {
		return 0, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), "Pid:"); ok {
			n, err := strconv.Atoi(strings.TrimSpace(v))
			if err != nil || n <= 0 {
				return 0, errors.New("peer process already exited")
			}
			return n, nil
		}
	}
	return 0, errors.New("no Pid line in the pidfd information")
}

// pidfdAlive: a pidfd becomes readable (POLLIN) when its process exits.
func pidfdAlive(fd int) bool {
	type pollFd struct {
		fd             int32
		events, revent int16
	}
	p := pollFd{fd: int32(fd), events: 0x1}
	var zero syscall.Timespec // ppoll, not poll: arm64 has no poll(2)
	n, _, errno := syscall.Syscall6(syscall.SYS_PPOLL, uintptr(unsafe.Pointer(&p)), 1, uintptr(unsafe.Pointer(&zero)), 0, 0, 0)
	return errno == 0 && n == 0
}
