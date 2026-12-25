package main

import (
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

func TestCgroupOfPicksTheSystemdHierarchy(t *testing.T) {
	const hybrid = "12:pids:/system.slice/webkit-runner.service\n11:name=systemd:/system.slice/hybrid-name.service\n0::/system.slice/webkit-runner.service\n"
	// A RHEL 8 style pure v1 host: the kernel still prints "0::/" for the unused v2 hierarchy.
	const rhel8 = "12:pids:/system.slice/webkit-runner.service\n2:memory:/system.slice/webkit-runner.service\n1:name=systemd:/system.slice/webkit-runner.service\n0::/\n"
	for _, tc := range []struct {
		name, content, want string
		v1, wantErr         bool
	}{
		{"cgroup v2", "0::/system.slice/webkit-runner.service\n", "/system.slice/webkit-runner.service", false, false},
		{"cgroup v2 without final newline", "0::/system.slice/webkit-runner.service", "/system.slice/webkit-runner.service", false, false},
		{"hybrid takes the 0:: line, not name=systemd", hybrid, "/system.slice/webkit-runner.service", false, false},
		{"hybrid with the unified line first", "0::/a.slice/u.service\n1:name=systemd:/b.slice/v.service\n", "/a.slice/u.service", false, false},
		{"pure v1", "12:cpu,cpuacct:/system.slice/x.service\n1:name=systemd:/system.slice/x.service\n", "/system.slice/x.service", true, false},
		{"pure v1 ignores the kernel's 0::/ line", rhel8, "/system.slice/webkit-runner.service", true, false},
		{"pure v1 with the name in a list", "3:cpu,name=systemd:/system.slice/y.service\n", "/system.slice/y.service", true, false},
		{"v1 without name=systemd", "12:cpu:/system.slice/x.service\n0::/\n", "", true, true},
		{"v2 without a 0:: line", "1:name=systemd:/system.slice/x.service\n", "", false, true},
		{"v1 controllers only", "12:cpu:/system.slice/x.service\n11:memory:/system.slice/x.service\n", "", false, true},
		{"empty", "", "", false, true},
		{"only garbage", "garbage\n\n:::\nnot a cgroup line\n", "", false, true},
		{"garbage around the line", "garbage\n0::/user.slice/u.service\nmore garbage\n", "/user.slice/u.service", false, false},
		{"0: with a controller is not the unified line", "0:cpu:/x\n", "", false, true},
		{"a path with colons stays whole", "0::/system.slice/a:b.service\n", "/system.slice/a:b.service", false, false},
		{"deleted cgroup suffix stays in the comparison", "0::/system.slice/x.service (deleted)\n", "/system.slice/x.service (deleted)", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := cgroupOf(tc.content, tc.v1)
			if (err != nil) != tc.wantErr || got != tc.want {
				t.Fatalf("got %q, %v; want %q, error=%t", got, err, tc.want, tc.wantErr)
			}
		})
	}
}

func TestReadCgroupOfThisProcess(t *testing.T) {
	data, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		t.Skip("no /proc/self/cgroup")
	}
	want, wantErr := cgroupOf(string(data), cgroupV1())
	got, err := readCgroup(os.Getpid())
	if (err != nil) != (wantErr != nil) || got != want {
		t.Fatalf("readCgroup: %q %v, want %q %v", got, err, want, wantErr)
	}
	if _, err := readCgroup(1 << 30); err == nil {
		t.Fatal("a missing process has no cgroup")
	}
}

func unixPair(t *testing.T) (*net.UnixConn, *net.UnixConn) {
	t.Helper()
	path := shortSocketPath(t, "p.sock")
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	client, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	server, err := ln.AcceptUnix()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { client.Close(); server.Close() })
	return client, server
}

func TestIdentifyPeerRefusesANonRootPeer(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("the test process is root: its connection is a root peer")
	}
	_, server := unixPair(t)
	cgroup, recheck, err := identifyPeer(server)
	want := "peer uid " + strconv.Itoa(os.Geteuid()) + " is not allowed"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got %q %v %v, want an error %q", cgroup, recheck != nil, err, want)
	}
	if cgroup != "" || recheck != nil {
		t.Fatal("a refused peer yields no cgroup")
	}
}

func TestIdentifyPeerOnARootPeerReportsItsCgroup(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs a uid 0 peer")
	}
	_, server := unixPair(t)
	cgroup, recheck, err := identifyPeer(server)
	if err != nil {
		t.Fatal(err)
	}
	own, err := readCgroup(os.Getpid())
	if err != nil || cgroup != own {
		t.Fatalf("cgroup %q, want %q (%v)", cgroup, own, err)
	}
	if recheck != nil {
		if again, err := recheck(); err != nil || again != own {
			t.Fatalf("recheck %q %v", again, err)
		}
	}
}

func TestIdentifyPeerOnAClosedConnectionIsAnError(t *testing.T) {
	_, server := unixPair(t)
	server.Close()
	if _, _, err := identifyPeer(server); err == nil {
		t.Fatal("a closed connection has no peer")
	}
}

func TestPidfdHelpersOnOurOwnProcess(t *testing.T) {
	fd, _, errno := syscall.Syscall(sysPidfdOpen, uintptr(os.Getpid()), 0, 0)
	if errno != 0 {
		t.Skipf("pidfd_open: %v", errno)
	}
	defer syscall.Close(int(fd))
	pid, err := pidfdPID(int(fd))
	if err != nil || pid != os.Getpid() {
		t.Fatalf("pidfdPID: %d %v", pid, err)
	}
	if !pidfdAlive(int(fd)) {
		t.Fatal("this process is alive")
	}
}

// The capability read of the launcher's peer check: CapEff of the PID, as for the runner's own start-time probe.
func TestReadPeerSetuidOnOurOwnProcess(t *testing.T) {
	got, err := readPeerSetuid("/proc", os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	want, err := processHasSetuid()
	if err != nil || got != want {
		t.Fatalf("readPeerSetuid %v, processHasSetuid %v %v", got, want, err)
	}
	if _, err := readPeerSetuid("/proc", 1<<30); err == nil {
		t.Fatal("a PID that does not exist must be an error")
	}
}

func TestInspectPeerOnARootPeerReportsItsCapabilities(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs a uid 0 peer")
	}
	_, server := unixPair(t)
	p, err := inspectPeer(server, rootOnly)
	if err != nil || p.capsErr != nil {
		t.Fatalf("%v %v", err, p.capsErr)
	}
	if want, _ := processHasSetuid(); p.setuid != want {
		t.Fatalf("setuid %v, want %v", p.setuid, want)
	}
}

// describePeer over a fake /proc: the cgroup and CAP_SETUID of the PID, and a capability read that fails is reported
// (capsErr), not hidden.
func TestDescribePeerReadsCgroupAndCapabilities(t *testing.T) {
	proc := t.TempDir()
	write := func(pid, name, text string) {
		if err := os.MkdirAll(filepath.Join(proc, pid), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(proc, pid, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cgroup := "1:name=systemd:" + runnerCgroup + "\n0::" + runnerCgroup + "\n"
	for pid, tc := range map[string]struct {
		capEff string
		setuid bool
	}{
		"100": {"00000000000000e0", true},  // the shipped unit
		"101": {"0000000000000040", false}, // CAP_SETGID alone
		"102": {"0000000000000000", false}, // after the switch
	} {
		write(pid, "cgroup", cgroup)
		write(pid, "status", "Name:\twebkit-runner\nCapEff:\t"+tc.capEff+"\n")
		n, _ := strconv.Atoi(pid)
		p, err := describePeer(proc, n)
		if err != nil || p.cgroup != runnerCgroup || p.capsErr != nil || p.setuid != tc.setuid {
			t.Errorf("pid %s: %+v %v, want setuid %v", pid, p, err, tc.setuid)
		}
	}
	write("103", "cgroup", cgroup) // no status file
	if p, err := describePeer(proc, 103); err != nil || p.capsErr == nil || p.setuid {
		t.Fatalf("unreadable capabilities: %+v %v", p, err)
	}
	if _, err := describePeer(proc, 104); err == nil {
		t.Fatal("no cgroup file must be an error")
	}
}
