package main

import (
	"slices"
	"strings"
	"testing"
)

// The floor of the server (backend/protocol_floor_test.go pins it there as literals; a server that is given less
// answers 422 runner_protocol_too_old and the runner never shows Online). These are the same literals, pinned on the
// runner's side: what the packaged runner really sends in its heartbeat must meet them.
var (
	floorBaseline = []string{"slots/1", "long_run/1", "cancel_signal/1", "catalog_root/1", "catalog_digest/1", "root_withheld/1"}
	floorLocal    = []string{"local_schedule/1", "local_overlap/1", "local_run_as/1"}
)

// installedRunnerJSON is the runner.json that packaging/install.sh writes for a plain install (no pin: add the ca_file
// line; no --smoke-task). install_sh_linux_test.go checks the script's output against it, and the floor test below
// decodes and validates it, so the installer's configuration is one the runner accepts (tasks: [] included). The launcher
// is pinned so that postinst's `setup` installs the launcher units, which the Phase 2 flip requires.
const installedRunnerJSON = `{
  "server": "https://cronhub.example.invalid",
  "runner_id": "1b0e3f9a-5c1d-4b7e-9a20-3d5f6a7b8c9d",
  "scope_id": "7c41d2e8-0f3a-4a6b-8c1d-9e2f3a4b5c6d",
  "environment": "prod",
  "state_dir": "/var/lib/webkit-runner",
  "poll_seconds": 2,
  "log_limit_bytes": 16384,
  "execution": {
    "catalog_exec": "launcher"
  },
  "tasks": []
}
`

func heartbeatCapabilities(t *testing.T, localSchedule bool) (caps []string, profile any) {
	t.Helper()
	text := installedRunnerJSON
	if localSchedule {
		text = strings.Replace(text, `"tasks": []`, `"local_schedule": true,`+"\n"+`  "tasks": []`, 1)
	}
	var cfg config
	if err := decodeJSON(strings.NewReader(text), &cfg); err != nil {
		t.Fatalf("the installer's runner.json does not decode: %v", err)
	}
	if err := cfg.validate(); err != nil {
		t.Fatalf("the installer's runner.json (tasks: []) does not validate: %v", err)
	}
	if len(cfg.Tasks) != 0 {
		t.Fatalf("tasks = %v, want none", cfg.Tasks)
	}
	f := &heartbeatServer{}
	client := testHTTPS(t, f.handler(t))
	service := newServiceRunner(cfg, client, nil, nil, "/etc/webkit-runner/runner.json")
	client.advertise = service.advertisement
	if err := client.heartbeat(t.Context(), service.catalogKeys()); err != nil {
		t.Fatal(err)
	}
	body := f.last()
	return bodyCaps(body), body["profile"]
}

func TestPackagedRunnerHeartbeatMeetsTheServerFloor(t *testing.T) {
	for _, local := range []bool{false, true} {
		caps, profile := heartbeatCapabilities(t, local)
		if profile == nil {
			t.Errorf("local_schedule=%v: the heartbeat has no profile", local)
		}
		for _, want := range floorBaseline {
			if !slices.Contains(caps, want) {
				t.Errorf("local_schedule=%v: heartbeat capabilities %v lack %s", local, caps, want)
			}
		}
		for _, c := range floorLocal {
			if got := slices.Contains(caps, c); got != local {
				t.Errorf("local_schedule=%v: %s present = %v", local, c, got)
			}
		}
	}
}
