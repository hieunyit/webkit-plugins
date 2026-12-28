package main

import (
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// Sub-PR 3B (runner-privilege.md 2.3, 3.5): the exec socket directory, the peer policy, hidepid and the reserved group.

func TestExecDirProblem(t *testing.T) {
	const self = 2001
	d := func(mode fs.FileMode, uid, gid uint32) dirStat {
		return dirStat{mode: fs.ModeDir | mode, uid: uid, gid: gid}
	}
	for _, tc := range []struct {
		name string
		st   dirStat
		self uint32
		want string // "" accepted
	}{
		{"non-root: 02750, self, group root", d(fs.ModeSetgid|0o750, self, 0), self, ""},
		{"no setgid", d(0o750, self, 0), self, "2750"},
		{"02751", d(fs.ModeSetgid|0o751, self, 0), self, "2750"},
		{"02770", d(fs.ModeSetgid|0o770, self, 0), self, "2750"},
		{"02755", d(fs.ModeSetgid|0o755, self, 0), self, "2750"},
		{"02700", d(fs.ModeSetgid|0o700, self, 0), self, "2750"},
		{"sticky added", d(fs.ModeSetgid|fs.ModeSticky|0o750, self, 0), self, "2750"},
		{"group not root", d(fs.ModeSetgid|0o750, self, 5), self, "not root"},
		{"foreign uid", d(fs.ModeSetgid|0o750, 1000, 0), self, "owned by uid 1000"},
		{"symlink", dirStat{mode: fs.ModeSymlink | fs.ModeSetgid | 0o750, uid: self}, self, "not a directory"},
		{"regular file", dirStat{mode: fs.ModeSetgid | 0o750, uid: self}, self, "not a directory"},
		{"root: 0700 as before", d(0o700, 0, 0), 0, ""},
		{"root: 0710 refused", d(0o710, 0, 0), 0, "0700"},
		{"root: 02750 refused by the root rule (group bits)", d(fs.ModeSetgid|0o750, 0, 0), 0, "0700"},
	} {
		err := execDirProblem(tc.st, tc.self)
		if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("%s: %v, want %q", tc.name, err, tc.want)
		}
	}
}

// The socket is 0600 for a root runner and 0660 in group access mode. Group access needs the directory 2750 group root,
// which only root can make, so the mode of the real socket is checked with the root rule and the group mode through
// execSocketMode, the one place listen takes it from; in group access mode a plain 0700 directory is refused.
func TestExecSocketMode(t *testing.T) {
	dir, err := os.MkdirTemp("", "wk")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "x.sock")
	s := newExecServer(path, nil)
	if err := s.listen(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	s.ln.Close()
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("root runner socket %v %v", info, err)
	}
	if execSocketMode(false) != 0o600 || execSocketMode(true) != 0o660 {
		t.Fatalf("modes %v %v", execSocketMode(false), execSocketMode(true))
	}
	if os.Geteuid() != 0 {
		g := newExecServer(filepath.Join(dir, "y.sock"), nil)
		g.groupAccess = true
		if err := g.listen(); err == nil {
			t.Fatalf("group access with a 0700 directory: %v", err)
		}
	}
}

func writePasswd(t *testing.T, content string) {
	t.Helper()
	old := passwdPath
	passwdPath = filepath.Join(t.TempDir(), "passwd")
	t.Cleanup(func() { passwdPath = old })
	if err := os.WriteFile(passwdPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// fakeProc writes /proc/<pid>/{cgroup,status} for one process.
func fakeProc(t *testing.T, pid, cgroup string) string {
	t.Helper()
	proc := t.TempDir()
	if err := os.MkdirAll(filepath.Join(proc, pid), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"cgroup": "0::" + cgroup + "\n1:name=systemd:" + cgroup + "\n", "status": "CapEff:\t0000000000000000\n"} {
		if err := os.WriteFile(filepath.Join(proc, pid, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return proc
}

const (
	runnerPasswd = "root:x:0:0::/root:/bin/sh\nwebkit-runner:x:2001:2001::/nonexistent:/usr/sbin/nologin\n"
	taskCgroup   = "/system.slice/cronhub-task-aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa.service"
)

func TestPeerPolicies(t *testing.T) {
	cred := func(uid, gid uint32) *syscall.Ucred { return &syscall.Ucred{Pid: 4242, Uid: uid, Gid: gid} }
	writePasswd(t, runnerPasswd)
	runnerProc := fakeProc(t, "4242", runnerCgroup)
	otherProc := fakeProc(t, "4242", "/system.slice/other.service")
	for _, tc := range []struct {
		name   string
		cred   *syscall.Ucred
		policy peerPolicy
		proc   string
		ok     bool
	}{
		{"exec accepts root", cred(0, 0), rootOnly, runnerProc, true},
		{"exec refuses the runner uid", cred(2001, 2001), rootOnly, runnerProc, false},
		{"exec refuses uid 1000", cred(1000, 1000), rootOnly, runnerProc, false},
		// A non-root peer in group root: the gid is never the test (M8).
		{"exec refuses uid 1000 with gid 0", cred(1000, 0), rootOnly, runnerProc, false},
		{"launcher accepts root", cred(0, 0), launcherPolicy, runnerProc, true},
		{"launcher accepts the runner uid", cred(2001, 2001), launcherPolicy, runnerProc, true},
		{"launcher refuses uid 1000", cred(1000, 1000), launcherPolicy, runnerProc, false},
		{"launcher refuses uid 1000 with gid 0", cred(1000, 0), launcherPolicy, runnerProc, false},
		{"launcher refuses the runner's gid on another uid", cred(1000, 2001), launcherPolicy, runnerProc, false},
	} {
		info, err := inspectCred(tc.cred, -1, tc.policy, tc.proc)
		if (err == nil) != tc.ok {
			t.Errorf("%s: %v", tc.name, err)
		}
		if tc.ok && info.cgroup != runnerCgroup {
			t.Errorf("%s: cgroup %q", tc.name, info.cgroup)
		}
	}
	// The cgroup stays the second factor: the launcher's handle refuses the runner uid outside the runner's unit, and
	// uid 1000 inside it was refused above.
	info, err := inspectCred(cred(2001, 2001), -1, launcherPolicy, otherProc)
	if err != nil || info.cgroup == runnerCgroup {
		t.Fatalf("%+v %v", info, err)
	}
	l := &launcher{peer: func(*net.UnixConn) (peerInfo, error) { return info, nil }}
	client, server := unixPair(t)
	defer client.Close()
	if reply, _ := l.handle(server); reply.OK || reply.Error != launcherErrPeer {
		t.Fatalf("a runner uid in another cgroup: %+v", reply)
	}
}

// The runner uid is read for each connection: a deleted user is refused at once, a recreated one with another uid is
// accepted under the new uid only.
func TestLauncherPolicyResolvesTheRunnerUIDPerConnection(t *testing.T) {
	proc := fakeProc(t, "4242", runnerCgroup)
	try := func(uid uint32) error {
		_, err := inspectCred(&syscall.Ucred{Pid: 4242, Uid: uid}, -1, launcherPolicy, proc)
		return err
	}
	writePasswd(t, runnerPasswd)
	if err := try(2001); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(passwdPath, []byte("root:x:0:0::/root:/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if try(2001) == nil {
		t.Fatal("the user was deleted: its old uid must be refused")
	}
	if err := try(0); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(passwdPath, []byte("root:x:0:0::/root:/bin/sh\nwebkit-runner:x:2077:2077::/x:/usr/sbin/nologin\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if try(2001) == nil || try(2077) != nil {
		t.Fatal("only the new uid is accepted after the user was recreated")
	}
	// A host without the user, or without a readable passwd, accepts only root. A runner user entry with uid 0 adds nothing.
	for _, content := range []string{"", "webkit-runner:x:0:0::/x:/bin/sh\n"} {
		if err := os.WriteFile(passwdPath, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if try(1000) == nil || try(0) != nil {
			t.Fatalf("passwd %q", content)
		}
	}
	passwdPath = filepath.Join(t.TempDir(), "missing")
	if got := launcherPolicy.uids(); len(got) != 1 || got[0] != 0 {
		t.Fatalf("no passwd: %v", got)
	}
}

// The launcher refuses a launcher/1 catalog start from a runner-uid peer: it lacks CAP_SETUID, and the Phase 3 drop-in
// is a signal of its own.
func TestLauncherV1CatalogStartRefusedForTheRunnerUser(t *testing.T) {
	f := newLauncherFixture(t, rootExecution())
	f.peerNoSetuid = true // what the runner user looks like
	f.wantRefused(lstart("catalog", "root", 600), launcherErrConfigRefused)
	g := newLauncherFixture(t, rootExecution())
	g.l.userDropIn = filepath.Join(t.TempDir(), "d", runnerUserDropIn)
	g.wantStarted(lstart("catalog", "root", 600))
	if reply := g.do(lop("stop")); !reply.OK {
		t.Fatalf("stop %+v", reply)
	}
	if err := os.MkdirAll(filepath.Dir(g.l.userDropIn), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(g.l.userDropIn, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	g.wantRefused(lstart("catalog", "root", 600), launcherErrConfigRefused)
	if p := newProductionLauncher("/c", "/h"); p.userDropIn != "/etc/systemd/system/webkit-runner.service.d/20-runner-user.conf" {
		t.Fatalf("userDropIn %q", p.userDropIn)
	}
}

func mountinfo(procOpts, superOpts string) []byte {
	return []byte("22 1 8:1 / / rw,relatime shared:1 - ext4 /dev/sda1 rw\n" +
		"23 22 0:21 / /proc " + procOpts + " shared:13 - proc proc " + superOpts + "\n" +
		"40 23 0:21 / /proc/sys ro - proc proc rw,hidepid=2\n") // another mount point: ignored
}

// twoProcMounts is a mount table with two /proc mounts (the second is on top): super options of each.
func twoProcMounts(first, second string) []byte {
	return []byte("22 1 8:1 / / rw,relatime shared:1 - ext4 /dev/sda1 rw\n" +
		"23 22 0:21 / /proc rw shared:13 - proc proc " + first + "\n" +
		"50 22 0:51 / /proc rw shared:14 - proc proc " + second + "\n")
}

// In a user namespace that does not map gids one to one the kernel's default exempt group is not the namespace's group 0.
func TestProcHidepidUserNamespace(t *testing.T) {
	for _, tc := range []struct {
		name   string
		info   []byte
		groups []uint32
		hidden bool
	}{
		{"no gid, group 0", mountinfo("rw", "rw,hidepid=2"), []uint32{0}, true},
		{"gid=0 printed, group 0", mountinfo("rw", "rw,hidepid=2,gid=0"), []uint32{0}, false},
		{"gid=998, member", mountinfo("rw", "rw,hidepid=2,gid=998"), []uint32{0, 998}, false},
		{"gid=998, group 0 only", mountinfo("rw", "rw,hidepid=2,gid=998"), []uint32{0}, true},
		{"no hidepid", mountinfo("rw", "rw"), []uint32{0}, false},
	} {
		if hidden, _ := procHidepid(tc.info, tc.groups, false); hidden != tc.hidden {
			t.Errorf("%s: hidden %v, want %v", tc.name, hidden, tc.hidden)
		}
	}
}

func TestIdentityGIDMap(t *testing.T) {
	for in, want := range map[string]bool{
		"         0          0 4294967295\n": true,
		"0 0 4294967295":                     true,
		"         0     100000      65536\n": false,
		"0 0 1\n":                            false,
		"0 0 4294967295\n1000 1000 1\n":      false,
		"":                                   false,
	} {
		if got := identityGIDMap([]byte(in)); got != want {
			t.Errorf("%q: %v, want %v", in, got, want)
		}
	}
}

func TestProcHidepid(t *testing.T) {
	for _, tc := range []struct {
		name   string
		info   []byte
		groups []uint32
		hidden bool
	}{
		{"hidepid=2", mountinfo("rw,nosuid,hidepid=2", "rw"), []uint32{2001}, true},
		{"hidepid=2 in the super options", mountinfo("rw,nosuid", "rw,hidepid=2"), []uint32{2001}, true},
		{"hidepid=1", mountinfo("rw", "rw,hidepid=1"), nil, true},
		{"hidepid=invisible", mountinfo("rw", "rw,hidepid=invisible"), nil, true},
		{"hidepid=noaccess", mountinfo("rw", "rw,hidepid=noaccess"), nil, true},
		{"hidepid=ptraceable", mountinfo("rw", "rw,hidepid=ptraceable"), nil, true},
		{"gid exemption, not a member", mountinfo("rw", "rw,hidepid=2,gid=100"), []uint32{2001}, true},
		{"gid exemption, member", mountinfo("rw", "rw,hidepid=2,gid=100"), []uint32{2001, 100}, false},
		{"gid exemption, invisible, member", mountinfo("rw", "rw,hidepid=invisible,gid=2001"), []uint32{2001}, false},
		// No gid= in mountinfo: the kernel's pid_gid is 0 (show_options omits it), so group 0 is exempt.
		{"no gid, group 0", mountinfo("rw", "rw,hidepid=2"), []uint32{0}, false},
		{"no gid, group 0 among others", mountinfo("rw", "rw,hidepid=invisible"), []uint32{2001, 0}, false},
		{"no gid, not group 0", mountinfo("rw", "rw,hidepid=2"), []uint32{1000}, true},
		{"gid=0 printed, group 0", mountinfo("rw", "rw,hidepid=2,gid=0"), []uint32{0}, false},
		{"gid=0 printed, not group 0", mountinfo("rw", "rw,hidepid=2,gid=0"), []uint32{1000}, true},
		{"gid=998, group 0 is not exempt", mountinfo("rw", "rw,hidepid=2,gid=998"), []uint32{0}, true},
		{"gid=998, member", mountinfo("rw", "rw,hidepid=2,gid=998"), []uint32{0, 998}, false},
		{"later gid overrides the earlier", mountinfo("rw,gid=998", "rw,hidepid=2,gid=0"), []uint32{0}, false},
		{"no groups at all, no gid", mountinfo("rw", "rw,hidepid=2"), nil, true},
		{"hidepid=0 no gid, group 0", mountinfo("rw", "rw,hidepid=0"), []uint32{0}, false},
		{"last /proc mount wins: plain after gid=998", twoProcMounts("rw,hidepid=2,gid=998", "rw,hidepid=2"), []uint32{0}, false},
		{"last /proc mount wins: gid=998 after plain", twoProcMounts("rw,hidepid=2", "rw,hidepid=2,gid=998"), []uint32{0}, true},
		{"last /proc mount wins: not hidden after hidden", twoProcMounts("rw,hidepid=2", "rw"), []uint32{1000}, false},
		{"hidepid=0", mountinfo("rw", "rw,hidepid=0"), nil, false},
		{"hidepid=off", mountinfo("rw", "rw,hidepid=off"), nil, false},
		{"none", mountinfo("rw,nosuid", "rw"), nil, false},
		{"no /proc line", []byte("22 1 8:1 / / rw - ext4 /dev/sda1 rw\n"), nil, false},
		{"empty", nil, nil, false},
	} {
		hidden, why := procHidepid(tc.info, tc.groups, true)
		if hidden != tc.hidden || hidden != (why != "") {
			t.Errorf("%s: hidden %v (%q), want %v", tc.name, hidden, why, tc.hidden)
		}
		if hidden && !strings.Contains(why, "gid=") {
			t.Errorf("%s: the log must name the fix: %q", tc.name, why)
		}
	}
}

// With hidepid the runner withholds everything: the probe asks nothing, the launcher stays unavailable with the reason.
func TestBlockedManagedExecStaysUnavailable(t *testing.T) {
	l := &fakeLauncher{}
	m := newManagedExec(l, nil)
	m.block("proc_hidepid: hidden")
	m.probe(t.Context())
	if m.available.Load() || m.unavailableCause() != "proc_hidepid: hidden" {
		t.Fatalf("available %v cause %q", m.available.Load(), m.unavailableCause())
	}
	if n := len(l.calls); n != 0 {
		t.Fatalf("a blocked runner asked the launcher %d times", n)
	}
}

func TestReservedGroupSupplementaryMembersAreRefused(t *testing.T) {
	// webkit-runner (uid 2001, gid 990 / 2002). "backup" is the passwd name of uid 1901.
	member := func(group, who string) hostView {
		h := reservedHost()
		read := h.readFile
		h.readFile = func(path string) ([]byte, error) {
			data, err := read(path)
			if path == "/etc/group" {
				data = []byte(strings.Replace(string(data), "webkit-runner:x:2002:", "webkit-runner:x:2002:"+who, 1))
			}
			return data, err
		}
		return h
	}
	// An account named in the member list: by its configured name and by the passwd name of its uid.
	if why, _ := accountRefusal(t, member("", "backup"), account{Name: "backup", UID: 1901, GID: 1901}); !strings.Contains(why, "member of the group webkit-runner") {
		t.Fatalf("configured name: %q", why)
	}
	if why, _ := accountRefusal(t, member("", "backup"), account{Name: "other", UID: 1901, GID: 1901}); !strings.Contains(why, "member of the group webkit-runner") {
		t.Fatalf("passwd name: %q", why)
	}
	if why, _ := accountRefusal(t, member("", "someone-else"), account{Name: "backup", UID: 1901, GID: 1901}); why != "" {
		t.Fatalf("another member must not matter: %q", why)
	}
	if why, _ := accountRefusal(t, reservedHost(), account{Name: "backup", UID: 1901, GID: 1901}); why != "" {
		t.Fatalf("no membership: %q", why)
	}
	// A catalog entry: the member list names the passwd name of its uid; in the runner's check and in the launcher.
	f := newCatalogLauncherFixture(t, func(c *config) { c.Tasks[0].UID, c.Tasks[0].GID = 1901, 1901 })
	f.l.host = member("", "backup")
	f.wantRefused(lcatalog(launcherAttempt, catalogEntryReport().key(), "", 600), launcherErrConfigRefused)
	f.mu.Lock()
	cfg := f.cfg
	f.mu.Unlock()
	if refused, _ := cfg.checkHost(member("", "backup")); refused.catalog[cfg.Tasks[0].key()] == "" {
		t.Fatal("the runner's host check did not disable the entry")
	}
	g := newCatalogLauncherFixture(t, func(c *config) { c.Tasks[0].UID, c.Tasks[0].GID = 1901, 1901 })
	g.l.host = member("", "nobody-here")
	g.wantStarted(lcatalog(launcherAttempt, catalogEntryReport().key(), "", 600))
}

func TestLauncherSocketVariantDiffersOnlyInGroupAndMode(t *testing.T) {
	v := launcherSocketTextRunnerGroup
	sock := unitSection(t, v, "Socket")
	for key, want := range map[string]string{"SocketGroup": "webkit-runner", "SocketMode": "0660", "SocketUser": "root", "ListenStream": launcherSocket, "Accept": "no"} {
		if got := sock[key]; len(got) != 1 || got[0] != want {
			t.Errorf("%s=%v, want %s", key, got, want)
		}
	}
	back := strings.NewReplacer("SocketMode=0660", "SocketMode=0600", "SocketGroup=webkit-runner", "SocketGroup=root",
		socketHeaderRunnerGroup, socketHeaderBase).Replace(v)
	if back != launcherSocketText {
		t.Errorf("the variant differs from the shipped socket in more than the group and mode:\n%s", v)
	}
	if !strings.Contains(v, "setup --runner-user") || strings.Contains(v, "Installed and enabled") {
		t.Error("the header must say who writes the variant")
	}
	data, err := os.ReadFile("packaging/cronhub-task-launcher-runner-group.socket")
	if err != nil || string(data) != v {
		t.Fatalf("packaging copy differs: %v", err)
	}
	// Plain setup keeps writing the 0600 text.
	if strings.Contains(launcherSocketText, "webkit-runner\n") || !strings.Contains(launcherSocketText, "SocketGroup=root") {
		t.Error("launcherSocketText must stay root only")
	}
}

func TestTmpfilesEntry(t *testing.T) {
	data, err := os.ReadFile("packaging/webkit-runner.tmpfiles")
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, l := range strings.Split(string(data), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			lines = append(lines, l)
		}
	}
	if len(lines) != 1 || strings.Join(strings.Fields(lines[0]), " ") != "d /run/webkit-runner 2750 webkit-runner root -" {
		t.Fatalf("%q", lines)
	}
}

// The production wrappers are pinned to their policies. The fixture names the test process's own euid as the runner user:
// the exec socket (identifyPeer) must still refuse it, and the launcher's (inspectLauncherPeer) must accept it exactly
// when /etc/passwd says so.
func TestProductionPeerChecksUseTheirPolicies(t *testing.T) {
	euid := os.Geteuid()
	if euid == 0 {
		t.Skip("root is allowed by both policies")
	}
	named := "root:x:0:0::/root:/bin/sh\nwebkit-runner:x:" + strconv.Itoa(euid) + ":" + strconv.Itoa(euid) + "::/x:/usr/sbin/nologin\n"
	writePasswd(t, named)
	_, server := unixPair(t)
	if _, _, err := identifyPeer(server); err == nil {
		t.Fatal("the exec socket must refuse the runner user's uid")
	}
	if _, err := inspectLauncherPeer(server); err != nil {
		t.Fatalf("the launcher must accept the runner user's uid: %v", err)
	}
	if err := os.WriteFile(passwdPath, []byte("root:x:0:0::/root:/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := inspectLauncherPeer(server); err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Fatalf("the launcher must refuse a uid the passwd does not name: %v", err)
	}
}

// The wiring of main: root is never blocked by hidepid, a non-root runner is, and only a non-root runner uses group access.
func TestHidepidAndGroupAccessWiring(t *testing.T) {
	hidden := mountinfo("rw", "rw,hidepid=2")
	if why := hidepidWhy(0, hidden, nil); why != "" {
		t.Fatalf("root on hidepid=2: %q", why)
	}
	why := hidepidWhy(2001, hidden, []uint32{2001})
	if why == "" || !strings.Contains(why, "restart the runner") {
		t.Fatalf("non-root on hidepid=2: %q", why)
	}
	if hidepidWhy(2001, mountinfo("rw", "rw"), nil) != "" {
		t.Fatal("not hidden")
	}
	if groupAccessFor(0) || !groupAccessFor(2001) {
		t.Fatal("group access is for a non-root runner only")
	}
	m := newManagedExec(&fakeLauncher{}, nil)
	blockOnHidepid(m, "")
	if m.blocked.Load() != nil {
		t.Fatal("nothing to block")
	}
	blockOnHidepid(m, why)
	m.probe(t.Context())
	if m.available.Load() || !strings.HasPrefix(m.unavailableCause(), "proc_hidepid: ") {
		t.Fatalf("available %v cause %q", m.available.Load(), m.unavailableCause())
	}
}

// Group membership counts by gid: another /etc/group line with the runner's gid, or its primary gid, is the runner's group.
func TestReservedGroupAliasesByGID(t *testing.T) {
	alias := func(line string) hostView {
		h := reservedHost()
		read := h.readFile
		h.readFile = func(path string) ([]byte, error) {
			data, err := read(path)
			if path == "/etc/group" {
				data = append(data, []byte(line)...)
			}
			return data, err
		}
		return h
	}
	for name, line := range map[string]string{
		"another name, the runner group's gid":   "wralias:x:2002:backup\n",
		"another name, the runner's primary gid": "runnerpg:x:990:backup\n",
	} {
		why, _ := accountRefusal(t, alias(line), account{Name: "backup", UID: 1901, GID: 1901})
		if !strings.Contains(why, "reserved for the runner") {
			t.Errorf("%s: %q", name, why)
		}
	}
	if why, _ := accountRefusal(t, alias("unrelated:x:2999:backup\n"), account{Name: "backup", UID: 1901, GID: 1901}); why != "" {
		t.Fatalf("an unrelated group: %q", why)
	}
}

// runCLI wires the managed executor through wireManaged: availability changes reach the heartbeat, and needV2 is set.
func TestWireManagedSetsOnChangeAndNeedV2(t *testing.T) {
	r := &runner{}
	m := newManagedExec(&fakeLauncher{}, nil)
	wireManaged(r, m, true, "")
	if m.onChange == nil || !m.needV2 {
		t.Fatalf("onChange nil %v, needV2 %v", m.onChange == nil, m.needV2)
	}
	if r.heartbeatNow.Load() {
		t.Fatal("no heartbeat requested yet")
	}
	m.setAvailable(true, "")
	if !r.heartbeatNow.Load() {
		t.Fatal("an availability change must request a heartbeat")
	}
	// A hidden /proc blocks, and the change callback is still wired.
	r2 := &runner{}
	m2 := newManagedExec(&fakeLauncher{}, nil)
	wireManaged(r2, m2, false, "hidden")
	if m2.onChange == nil || m2.blocked.Load() == nil {
		t.Fatal("blocked and wired")
	}
}
