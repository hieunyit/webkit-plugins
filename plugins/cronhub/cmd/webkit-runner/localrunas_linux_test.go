package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// local_run_as/1 (managed-scripts.md 4.3, follow-up 2): a Local report of a started catalog tick says what the run was,
// so the center does not have to guess it from the catalog it holds at report time. The report always carries it.

type runAsServer struct {
	mu     sync.Mutex
	aware  bool // the server decodes run_as on a report; otherwise it refuses it with 422 unknown_field
	bodies []map[string]any
}

func (f *runAsServer) handler() http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		data := new(bytes.Buffer)
		_, _ = data.ReadFrom(req.Body)
		var loose map[string]any
		_ = json.Unmarshal(data.Bytes(), &loose)
		f.bodies = append(f.bodies, loose)
		var into any = &struct {
			binding
			JobID        string    `json:"job_id"`
			RevisionID   string    `json:"revision_id"`
			EventID      string    `json:"event_id"`
			ScheduledFor time.Time `json:"scheduled_for"`
			StartedAt    time.Time `json:"started_at"`
			FinishedAt   time.Time `json:"finished_at"`
			Status       string    `json:"status"`
			ExitCode     *int      `json:"exit_code"`
			Log          string    `json:"log"`
			Reason       string    `json:"reason"`
		}{}
		if f.aware {
			into = &localReport{}
		}
		if err := decodeJSON(bytes.NewReader(data.Bytes()), into); err != nil {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": "validation_failed", "status": 422,
				"errors": []map[string]any{{"pointer": "/run_as", "code": "unknown_field"}}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "recorded"})
	}
}

func startedReport(run string) localReport {
	started, finished := time.Date(2026, 12, 25, 10, 0, 1, 0, time.UTC), time.Date(2026, 12, 25, 10, 0, 2, 0, time.UTC)
	return localReport{JobID: testJob, RevisionID: testRevision, EventID: "10000000-0000-4000-8000-0000000000a1",
		ScheduledFor: time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC), StartedAt: &started, FinishedAt: &finished, Status: "succeeded", RunAs: run}
}

func TestLocalReportSendsRunAs(t *testing.T) {
	f := &runAsServer{aware: true}
	client := testHTTPS(t, f.handler())
	if err := client.localReport(t.Context(), startedReport(runAsRoot)); err != nil {
		t.Fatal(err)
	}
	if len(f.bodies) != 1 || f.bodies[0]["run_as"] != "root" {
		t.Fatalf("%v", f.bodies)
	}
}

// A 422 on run_as is an error for the caller: one request, the member is not given up, the next report carries it.
func TestLocalReportRefusalKeepsRunAs(t *testing.T) {
	f := &runAsServer{}
	client := testHTTPS(t, f.handler())
	for i := 0; i < 2; i++ {
		if err := client.localReport(t.Context(), startedReport(runAsRoot)); err == nil {
			t.Fatal("a refused report must fail")
		}
	}
	if len(f.bodies) != 2 || f.bodies[0]["run_as"] != "root" || f.bodies[1]["run_as"] != "root" {
		t.Fatalf("%v", f.bodies)
	}
}

func TestLocalAdvertisesRunAsWithLocalSchedule(t *testing.T) {
	if strings.Contains(strings.Join(advertisedCapabilities(config{}), ","), localRunAsCapability) {
		t.Fatal("local_run_as/1 without Local")
	}
	if !strings.Contains(strings.Join(advertisedCapabilities(config{LocalSchedule: true}), ","), localRunAsCapability) {
		t.Fatal("no local_run_as/1 with Local")
	}
}

// The report of a started catalog tick carries what the entry was when the run started; one that did not start, a
// script tick and the report of a run recovered after a restart carry nothing (the center falls back to its catalog).
func TestLocalReportCarriesWhatTheCatalogRunWas(t *testing.T) {
	for _, tc := range []struct {
		name string
		uid  uint32
		want string
	}{{"root entry", 0, runAsRoot}, {"plain entry", 65534, runAsCatalog}} {
		t.Run(tc.name, func(t *testing.T) {
			f := newLocalFixture(t)
			f.r.config.Tasks[0].UID, f.r.config.Tasks[0].GID = tc.uid, tc.uid
			f.own()
			for _, step := range []time.Duration{30 * time.Second, 30 * time.Second, 60 * time.Second, 60 * time.Second} {
				f.advance(step)
				f.tick()
				f.settle()
			}
			f.center.mu.Lock()
			defer f.center.mu.Unlock()
			ok := 0
			for _, r := range f.center.reports {
				if r.Status == "succeeded" {
					ok++
				}
				if r.Status == "succeeded" && r.RunAs != tc.want {
					t.Fatalf("run_as %q, want %q: %+v", r.RunAs, tc.want, r)
				}
			}
			if ok == 0 {
				t.Fatal("no started report")
			}
		})
	}
}

func TestLocalRunAsIsNotPersistedInTheStateFile(t *testing.T) {
	data, err := json.Marshal(localRun{Tick: time.Unix(0, 0).UTC(), EventID: "e", RunAs: runAsRoot})
	if err != nil || strings.Contains(string(data), "run_as") {
		t.Fatalf("%s %v", data, err)
	}
}
