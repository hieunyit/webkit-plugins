package main

import (
	"log"
	"os"
	"slices"
	"strconv"
	"strings"
)

// A runner that is not root reads /proc/<pid>/cgroup and /proc/<pid>/status of the task-exec helper (uid 0, not dumpable)
// to authenticate it (peer_linux.go). Both files are world readable, but a /proc mounted with hidepid=1, 2 or invisible
// (or ptraceable) hides the PID of another user's process from a process that is not in the exempt group (gid=). The
// runner then cannot identify any helper and no managed task can start. It is detected at start; the runner keeps
// running (heartbeat and incident stay visible) with the catalog withheld.

// procHidepid reports whether mountinfo (the content of /proc/self/mountinfo) mounts /proc with a hidepid setting that
// hides other users' processes from a process whose groups are myGroups. The last /proc mount in the file is the one in
// effect. Members of the group named by gid= are exempt. Without a gid= option the kernel's default applies: pid_gid is
// GLOBAL_ROOT_GID (0), has_pid_permissions exempts members of group 0, and show_options prints gid= only when it is not
// 0, so a mountinfo without gid= means "group 0 is exempt", not "no group is". A later gid= overrides. That default
// is the kernel's GLOBAL_ROOT_GID, the host's group 0: it is the namespace's group 0 only when the user namespace maps
// gids one to one. rootExempt says whether it may be assumed (identityGIDMap): when false (a user namespace such as
// unprivileged LXC, or an unreadable gid_map) a mountinfo without gid= exempts no group the caller can name. It does not
// report a failure to parse: a mountinfo that does not show /proc is "not hidden", because the runner then finds out on the first helper (which is refused, and logged).
func procHidepid(mountinfo []byte, myGroups []uint32, rootExempt bool) (hidden bool, why string) {
	var opts []string
	for _, line := range strings.Split(string(mountinfo), "\n") {
		// id parent major:minor root mountpoint mountopts [optional fields...] - fstype source superopts
		pre, post, ok := strings.Cut(line, " - ")
		if !ok {
			continue
		}
		f := strings.Fields(pre)
		g := strings.Fields(post)
		if len(f) < 6 || f[4] != "/proc" || len(g) < 3 || g[0] != "proc" {
			continue
		}
		opts = append(strings.Split(f[5], ","), strings.Split(g[2], ",")...)
	}
	hide, gid := false, int64(-1)
	if rootExempt {
		gid = 0 // the kernel's default pid_gid (not shown in mountinfo)
	}
	for _, o := range opts {
		k, v, _ := strings.Cut(o, "=")
		switch k {
		case "hidepid":
			switch v {
			case "1", "2", "4", "noaccess", "invisible", "ptraceable":
				hide = true
			default:
				hide = false
			}
		case "gid":
			if n, err := strconv.ParseUint(v, 10, 32); err == nil {
				gid = int64(n)
			}
		}
	}
	if !hide {
		return false, ""
	}
	if gid >= 0 && slices.Contains(myGroups, uint32(gid)) {
		return false, ""
	}
	return true, "/proc is mounted with hidepid and the runner's groups are not exempt (gid= names another group, or none: the default is group 0): " +
		"it cannot see the task helpers it must authenticate. Mount /proc with gid=<the " + runnerUserName + " group id> " +
		"(and the runner in that group), or remove hidepid, then restart the runner"
}

// identityGIDMap reports whether gidMap (the content of /proc/self/gid_map) is the identity map of the initial user
// namespace, "0 0 4294967295": only then is the namespace's group 0 the kernel's GLOBAL_ROOT_GID. Any other map (an
// unprivileged container maps its 0 to e.g. 100000) or none is false.
func identityGIDMap(gidMap []byte) bool {
	f := strings.Fields(string(gidMap))
	return len(f) == 3 && f[0] == "0" && f[1] == "0" && f[2] == "4294967295"
}

// hidepidWhy is the decision of hostProcHidden on given facts: "" for root (it sees every PID) and for /proc that is
// not hidden from the groups, else the reason. A seam for tests.
func hidepidWhy(euid int, mountinfo []byte, groups []uint32) string {
	if euid == 0 {
		return ""
	}
	// A runner is not in group 0, so the default exemption never applies to it: rootExempt is irrelevant here.
	_, why := procHidepid(mountinfo, groups, false)
	return why
}

// hostProcHidden is the start-time check of a non-root runner: the reason in words, or "" (root, not hidden, or the
// mount table cannot be read: the first refused helper then shows the problem).
func hostProcHidden() string {
	data, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return ""
	}
	groups := []uint32{uint32(os.Getegid())}
	if gs, err := os.Getgroups(); err == nil {
		for _, g := range gs {
			groups = append(groups, uint32(g))
		}
	}
	return hidepidWhy(os.Geteuid(), data, groups)
}

// groupAccessFor: a runner that is not root uses the setgid directory and the 0660 socket.
func groupAccessFor(euid int) bool { return euid != 0 }

// blockOnHidepid withholds the catalog and scripts when /proc hides the helpers (why from hostProcHidden).
func blockOnHidepid(m *managedExec, why string) {
	if why == "" {
		return
	}
	log.Printf("proc_hidepid: %s", why)
	m.block("proc_hidepid: " + why)
}

// wireManaged connects the managed executor to the runner: catalog entries need launcher/2, a change of availability
// sends a heartbeat at once, and a hidden /proc (why, from hostProcHidden) withholds everything (fail closed: the
// helpers cannot be authenticated).
func wireManaged(r *runner, m *managedExec, needV2 bool, hiddenWhy string) {
	m.needV2 = needV2
	m.onChange = r.heartbeatSoon
	blockOnHidepid(m, hiddenWhy)
}
