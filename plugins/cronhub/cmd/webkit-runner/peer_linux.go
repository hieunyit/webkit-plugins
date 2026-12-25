package main

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

// Caller authentication on the launcher socket and on the runner's exec socket (managed-scripts.md 4.4, T17): the peer
// must have an allowed uid (peerPolicy: 0 on the exec socket; 0 or the runner user's uid on the launcher socket,
// runner-privilege.md 2.3) and its cgroup must be exactly the expected unit. The cgroup is read through SO_PEERPIDFD where the
// kernel offers it (Linux 6.5 and later), so a reused PID cannot pass; otherwise from /proc/<pid>/cgroup, and the
// caller reads it a second time after the request (recheck).

// soPeerPidfd is SO_PEERPIDFD (Linux 6.5).
const soPeerPidfd = 77

// cgroupOf returns the systemd cgroup path in the content of /proc/<pid>/cgroup: the "0::" line on cgroup v2 and
// hybrid hosts (v1 false), the line of the name=systemd hierarchy on pure v1 hosts (v1 true), where a kernel with
// cgroup2 support still prints a "0::/" line that systemd does not use. Any other line is ignored; a missing line is an
// error. The comparison the callers make is an exact string match.
func cgroupOf(content string, v1 bool) (string, error) {
	for _, line := range strings.Split(content, "\n") {
		parts := strings.SplitN(line, ":", 3)
		if len(parts) != 3 {
			continue
		}
		if !v1 && parts[0] == "0" && parts[1] == "" {
			return parts[2], nil
		}
		if v1 {
			for _, c := range strings.Split(parts[1], ",") {
				if c == "name=systemd" {
					return parts[2], nil
				}
			}
		}
	}
	if v1 {
		return "", errors.New("no name=systemd line in the cgroup file")
	}
	return "", errors.New("no 0:: line in the cgroup file")
}

// hostCgroupV1 reports a pure cgroup v1 host: neither the unified hierarchy at /sys/fs/cgroup (v2) nor the one at
// /sys/fs/cgroup/unified (hybrid) is mounted.
func hostCgroupV1() bool {
	for _, p := range []string{"/sys/fs/cgroup/cgroup.controllers", "/sys/fs/cgroup/unified/cgroup.controllers"} {
		if _, err := os.Stat(p); err == nil {
			return false
		}
	}
	if _, err := os.Stat("/sys/fs/cgroup/unified"); err == nil {
		return false
	}
	return true
}

var cgroupV1 = sync.OnceValue(hostCgroupV1)

func readCgroup(pid int) (string, error) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cgroup")
	if err != nil {
		return "", err
	}
	return cgroupOf(string(data), cgroupV1())
}

// peerIdentify authenticates a connection's peer: it must be uid 0, and its systemd cgroup path is returned for the
// caller to compare exactly. When the cgroup was read without a pidfd, recheck reads it again: the caller calls it after
// the peer's request, so a PID that exited and was reused in between gives another answer (or none) and is refused.
type peerIdentify func(conn *net.UnixConn) (cgroup string, recheck func() (string, error), err error)

// peerPolicy says which uids a socket accepts. uids is evaluated for every connection, so that a uid that appears or
// disappears (the runner user is created or deleted) is seen by the next connection and never remembered.
type peerPolicy struct{ uids func() []uint32 }

// rootOnly is the exec socket's policy: the task-exec helper is uid 0 until its own drop.
var rootOnly = peerPolicy{uids: func() []uint32 { return []uint32{0} }}

// passwdPath is where the launcher looks up the runner user (tests replace it).
var passwdPath = "/etc/passwd"

// launcherPolicy is the launcher's: root, and the runner user when /etc/passwd has it (resolved on each connection).
// Without the user (every host before the Phase 3 release) it is rootOnly.
var launcherPolicy = peerPolicy{uids: func() []uint32 {
	uids := []uint32{0}
	if data, err := os.ReadFile(passwdPath); err == nil {
		for _, u := range runnerUIDsIn(data) {
			if u != 0 { // a runner user with uid 0 is no new peer, and must never widen anything
				uids = append(uids, u)
			}
		}
	}
	return uids
}}

func runnerUIDsIn(passwd []byte) []uint32 {
	uids, _ := passwdByName(passwd, runnerUserName)
	return uids
}

// peerUIDAllowed checks the uid of the peer's SO_PEERCRED against the policy. Only the uid counts: the gid of a
// connecting process is whatever its owner chose (supplementary groups let a member of group root reach the socket
// file, and the cgroup match is what refuses it).
func peerUIDAllowed(cred *syscall.Ucred, p peerPolicy) error {
	if p.uids == nil || !slices.Contains(p.uids(), cred.Uid) {
		return fmt.Errorf("peer uid %d is not allowed", cred.Uid)
	}
	return nil
}

// identifyPeer is the production peerIdentify (the runner's exec socket: uid 0 only).
func identifyPeer(conn *net.UnixConn) (string, func() (string, error), error) {
	p, err := inspectPeer(conn, rootOnly)
	return p.cgroup, p.recheck, err
}

// inspectLauncherPeer is the launcher's production peerInspect.
func inspectLauncherPeer(conn *net.UnixConn) (peerInfo, error) {
	return inspectPeer(conn, launcherPolicy)
}

// peerInfo is what the launcher learns about an authenticated peer: its cgroup (and the recheck, as for
// peerIdentify), and whether the peer process holds CAP_SETUID in its effective set. capsErr is set when the
// capabilities could not be read; the connection is not refused for that, but every decision that depends on them
// fails closed (runner-privilege.md 3.1: a runner without CAP_SETUID runs the launcher model).
type peerInfo struct {
	cgroup  string
	recheck func() (string, error)
	setuid  bool
	capsErr error
}

// peerInspect is the launcher's peer check (inspectPeer in production).
type peerInspect func(conn *net.UnixConn) (peerInfo, error)

// inspectPeer authenticates the peer as identifyPeer always has, and reads its capabilities from the same PID in the
// same window as the cgroup.
//
// With SO_PEERPIDFD both reads happen while the pidfd pins the process, and the liveness check after them covers both.
// Without it (T26) the PID could be reused between the reads; the cgroup recheck after the request still refuses a
// PID that left the runner's cgroup. A wrong "holds CAP_SETUID" needs a status read of a process outside that cgroup
// (no process inside it holds CAP_SETUID once the unit's bounding set is empty: the set is inherited and
// NoNewPrivileges blocks set-uid gains) while both cgroup reads see the runner's: two reuses of the same PID within one
// request. The launcher also refuses on the drop-in file, which no PID race affects.
func inspectPeer(conn *net.UnixConn, p peerPolicy) (peerInfo, error) {
	raw, err := conn.SyscallConn()
	if err != nil {
		return peerInfo{}, err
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
		return peerInfo{}, err
	}
	if credErr != nil {
		return peerInfo{}, credErr
	}
	if pidfd >= 0 {
		defer syscall.Close(pidfd)
	}
	return inspectCred(cred, pidfd, p, "/proc")
}

// inspectCred is inspectPeer after the socket options were read (a seam: tests give it a credential and a fake /proc).
func inspectCred(cred *syscall.Ucred, pidfd int, p peerPolicy, procDir string) (peerInfo, error) {
	var err error
	if err := peerUIDAllowed(cred, p); err != nil {
		return peerInfo{}, err
	}
	pid := int(cred.Pid)
	if pidfd >= 0 {
		if pid, err = pidfdPID(pidfd); err != nil {
			return peerInfo{}, err
		}
	}
	info, err := describePeer(procDir, pid)
	if err != nil {
		return peerInfo{}, err
	}
	if pidfd >= 0 {
		// The pidfd pins the process: if it is still alive after the reads, they were of the peer itself.
		if !pidfdAlive(pidfd) {
			return peerInfo{}, errors.New("peer exited while its cgroup was read")
		}
		return info, nil
	}
	info.recheck = func() (string, error) { return readCgroup(pid) }
	return info, nil
}

// describePeer reads the cgroup and the capabilities of one PID under procDir ("/proc" in production).
func describePeer(procDir string, pid int) (peerInfo, error) {
	data, err := os.ReadFile(filepath.Join(procDir, strconv.Itoa(pid), "cgroup"))
	if err != nil {
		return peerInfo{}, err
	}
	cgroup, err := cgroupOf(string(data), cgroupV1())
	if err != nil {
		return peerInfo{}, err
	}
	info := peerInfo{cgroup: cgroup}
	info.setuid, info.capsErr = readPeerSetuid(procDir, pid)
	return info, nil
}

func readPeerSetuid(procDir string, pid int) (bool, error) {
	data, err := os.ReadFile(filepath.Join(procDir, strconv.Itoa(pid), "status"))
	if err != nil {
		return false, err
	}
	return statusHasCap(data, capSetuid)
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
