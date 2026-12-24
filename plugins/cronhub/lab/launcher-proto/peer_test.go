// LAB-ONLY. Unit test of the per-hierarchy /proc/<pid>/cgroup parsing rule of the ADR (section 4.4, "Caller
// authentication"). Real v1/hybrid hosts are not available in the container lab; these are samples of the formats.
package main

import "testing"

func TestCgroupLine(t *testing.T) {
	const want = "/system.slice/webkit-runner.service"
	cases := []struct {
		name, in, path, mode string
		err                  bool
	}{
		{"v2", "0::/system.slice/webkit-runner.service\n", want, "unified", false},
		{"hybrid (Ubuntu 20.04): 0:: wins, v1 lines ignored",
			"12:pids:/system.slice/webkit-runner.service\n1:name=systemd:/system.slice/webkit-runner.service\n0::/system.slice/webkit-runner.service\n", want, "unified", false},
		{"pure v1 (RHEL 8): name=systemd line",
			"11:memory:/system.slice/webkit-runner.service\n1:name=systemd:/system.slice/webkit-runner.service\n", want, "v1", false},
		{"pure v1: other controllers only", "11:memory:/system.slice/webkit-runner.service\n", "", "", true},
		{"v1 with comounted controllers", "5:cpu,cpuacct:/x\n1:name=systemd:/system.slice/webkit-runner.service\n", want, "v1", false},
		{"empty", "", "", "", true},
		{"hybrid but 0:: names another unit", "1:name=systemd:/system.slice/webkit-runner.service\n0::/system.slice/evil.service\n", "/system.slice/evil.service", "unified", false},
	}
	for _, c := range cases {
		p, m, err := cgroupLine(c.in)
		if (err != nil) != c.err || p != c.path || m != c.mode {
			t.Errorf("%s: got (%q,%q,%v) want (%q,%q,err=%v)", c.name, p, m, err, c.path, c.mode, c.err)
		}
	}
}
