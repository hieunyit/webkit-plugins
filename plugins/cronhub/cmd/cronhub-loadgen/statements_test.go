package main

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestClassifyStatement(t *testing.T) {
	cases := []struct {
		q, class string
	}{
		{"SELECT core_api.machine_require($1)", classRequest},
		{"WITH mine AS MATERIALIZED ( SELECT id FROM cronhub.execution_attempts WHERE runner_id=$1", classRequest},
		{"UPDATE cronhub.execution_attempts SET status=$2,version=$3 WHERE id=$1", classRequest},
		{"SELECT core_api.audit_append($1,$2)", classRequest},
		{"DELETE FROM cronhub.execution_attempts WHERE id = ANY($1)", classBackground},
		{"DELETE FROM cronhub.job_executions WHERE id = ANY($1)", classBackground},
		{"SELECT c.id, c.created_at, (SELECT count(*) FROM cronhub.execution_targets t JOIN cronhub.execution_attempts a ON a.target_id=t.id WHERE t.execution_id=c.id) AS attempts", classBackground},
		{"WITH ticks AS ( SELECT j.id AS job_id, j.scope_id, j.env, j.active_revision_id AS revision_id, g.t, r.target_ids FROM cronhub.jobs j JOIN cronhub.job_revisions r ON r.id=j.active_revision_id CROSS JOIN LATERAL generate_series($2) ), ex AS ( INSERT INTO cronhub.job_executions (id, scope_id) SELECT 1", classHarness},
		{"DELETE FROM cronhub.incident_events WHERE finished_at <= $1", classBackground},
		{"DELETE FROM cronhub.incident_pair_state WHERE last_success_at <= $1", classBackground},
		// endEventsSQL runs in the result API (MirrorFinished): counted.
		{"DELETE FROM cronhub.incident_events e USING ( SELECT t.job_id, t.runner_id, a.finished_at FROM cronhub.execution_attempts a", classUnclassified},
		// Core's plugin_backends() reads pg_stat_activity but is not the harness.
		{"SELECT a.pid, a.usename::text, a.backend_start FROM pg_stat_activity a", classUnclassified},
		{"SELECT (SELECT count(*) FROM cronhub.job_executions WHERE created_at < now() - interval $1), (SELECT count(*) FROM cronhub.job_executions)", classHarness},
		{"SELECT count(*) FROM pg_stat_activity WHERE datname=current_database()", classHarness},
		{"SELECT $1||n.nspname||pgstatindex(c.oid::regclass)", classHarness},
		{"SELECT count(*), coalesce(extract($1 FROM now()-min(created_at)),$2) FROM cronhub.job_executions", classHarness},
		{"SELECT count(*), $1 FROM cronhub.execution_attempts", classHarness},
		{"SELECT count(*) FROM cronhub.execution_attempts WHERE finished_at < now() - interval '30 days'", classHarness},
		// A statement nobody described stays in R5.
		{"SELECT 1 FROM cronhub.something_new WHERE id=$1", classUnclassified},
		// Prefix match only: a request statement that merely mentions a retention table is not excluded.
		{"SELECT id FROM cronhub.execution_attempts WHERE runner_id=$1 AND DELETE FROM cronhub.execution_attempts WHERE id = ANY($1)", classUnclassified},
	}
	for _, c := range cases {
		if got, _ := classifyStatement(c.q); got != c.class {
			t.Errorf("%q: class %s, want %s", c.q, got, c.class)
		}
	}
}

func TestSplitStatementsFiltersAndAccounts(t *testing.T) {
	raw := []rawStatement{
		{Query: "DELETE FROM cronhub.execution_attempts WHERE id = ANY($1)", Calls: 100, MeanMS: 140, Rows: 6800, TotalMS: 14000},
		{Query: "SELECT (SELECT count(*) FROM cronhub.job_executions WHERE created_at < now()", Calls: 10, MeanMS: 720, TotalMS: 7200},
		{Query: "SELECT core_api.machine_require($1)", Calls: 1000, MeanMS: 0.9, TotalMS: 900},
		{Query: "SELECT 1 FROM cronhub.something_new", Calls: 10, MeanMS: 80, TotalMS: 800},
	}
	r := splitStatements(raw, 8)
	if len(r.Top) != 2 || r.Top[0].Query != "SELECT core_api.machine_require($1)" || r.Top[1].Class != classUnclassified {
		t.Fatalf("top %+v", r.Top)
	}
	if r.Class[classBackground].N != 1 || r.Class[classBackground].TotalMS != 14000 || r.Class[classHarness].N != 1 {
		t.Fatalf("classes %+v", r.Class)
	}
	if r.DeletedAttempts != 6800 {
		t.Fatalf("deleted %d", r.DeletedAttempts)
	}
	g := requestStatementGate(r, true)
	if g.OK == nil || *g.OK { // the unclassified statement has 80 ms mean: counted, fails
		t.Fatalf("gate %+v", g)
	}
	if !strings.Contains(g.Observed, "background 1 statements 14.0 s") || !strings.Contains(g.Observed, "harness 1 statements 7.2 s") {
		t.Fatalf("excluded not shown: %s", g.Observed)
	}
	// Without the unclassified statement it passes.
	r = splitStatements(raw[:3], 8)
	if g = requestStatementGate(r, true); g.OK == nil || !*g.OK {
		t.Fatalf("gate %+v", g)
	}
	// Only excluded statements: not measured, not a pass.
	r = splitStatements(raw[:2], 8)
	if g = requestStatementGate(r, true); g.OK != nil {
		t.Fatalf("gate %+v", g)
	}
	if g = requestStatementGate(statementReport{}, false); g.OK != nil {
		t.Fatalf("gate %+v", g)
	}
}

func TestSplitStatementsTopLimit(t *testing.T) {
	var raw []rawStatement
	for i := 0; i < 12; i++ {
		raw = append(raw, rawStatement{Query: "SELECT x FROM cronhub.n" + string(rune('a'+i)), Calls: 1, MeanMS: float64(i), TotalMS: float64(i)})
	}
	r := splitStatements(raw, 8)
	if len(r.Top) != 8 || r.Top[0].MeanMS != 11 {
		t.Fatalf("top %d %+v", len(r.Top), r.Top[0])
	}
}

func okOf(g gateRow) string {
	switch {
	case g.OK == nil:
		return "NM"
	case *g.OK:
		return "PASS"
	}
	return "FAIL"
}

func gateByID(rows []gateRow) map[string]string {
	m := map[string]string{}
	for _, g := range rows {
		m[g.ID] = okOf(g)
	}
	return m
}

func TestRetentionGates(t *testing.T) {
	ok := []coreJob{{Name: "cronhub.archive_reconcile", Status: "succeeded", N: 168, P95: 10.4, Max: 10.487}, {Name: "cronhub.dispatch", Status: "failed", N: 3, Max: 99}}
	cases := []struct {
		name string
		jobs []coreJob
		ret  retentionReport
		want map[string]string
	}{
		{"soak2 shape", ok, retentionReport{OldStart: 3494967, OldEnd: 201040, DeletedAttempts: 3280360},
			map[string]string{"R6-budget": "PASS", "R6-runs": "PASS", "R6-drain": "PASS"}},
		{"slow pass", []coreJob{{Name: retentionJob, Status: "succeeded", N: 5, Max: 11.2}}, retentionReport{OldStart: 10, OldEnd: 5, DeletedAttempts: -1},
			map[string]string{"R6-budget": "FAIL", "R6-runs": "PASS", "R6-drain": "PASS"}},
		{"requeued then succeeded", []coreJob{{Name: retentionJob, Status: "succeeded", N: 5, Max: 10.3, Retried: 1}}, retentionReport{OldStart: 10, OldEnd: 5, DeletedAttempts: -1},
			map[string]string{"R6-budget": "PASS", "R6-runs": "FAIL", "R6-drain": "PASS"}},
		{"cancelled", []coreJob{{Name: retentionJob, Status: "cancelled", N: 1, Max: 3}}, retentionReport{OldStart: 10, OldEnd: 5, DeletedAttempts: -1},
			map[string]string{"R6-budget": "PASS", "R6-runs": "FAIL", "R6-drain": "PASS"}},
		{"running past budget", []coreJob{{Name: retentionJob, Status: "running", N: 1, RunningOver: 1, RunningAge: 40}}, retentionReport{OldStart: 10, OldEnd: 5, DeletedAttempts: -1},
			map[string]string{"R6-budget": "FAIL", "R6-runs": "PASS", "R6-drain": "PASS"}},
		{"failed in budget", []coreJob{{Name: retentionJob, Status: "failed", N: 1, Max: 2}}, retentionReport{OldStart: 10, OldEnd: 5, DeletedAttempts: -1},
			map[string]string{"R6-budget": "PASS", "R6-runs": "FAIL", "R6-drain": "PASS"}},
		{"backlog grows", ok, retentionReport{OldStart: 100, OldEnd: 101, DeletedAttempts: 5},
			map[string]string{"R6-budget": "PASS", "R6-runs": "PASS", "R6-drain": "FAIL"}},
		{"unchanged backlog", ok, retentionReport{OldStart: 100, OldEnd: 100, DeletedAttempts: 0},
			map[string]string{"R6-budget": "PASS", "R6-runs": "PASS", "R6-drain": "FAIL"}},
		{"backlog gone", ok, retentionReport{OldStart: 100, OldEnd: 0, DeletedAttempts: 100},
			map[string]string{"R6-budget": "PASS", "R6-runs": "PASS", "R6-drain": "PASS"}},
		{"no history", ok, retentionReport{OldStart: 0, OldEnd: 0, DeletedAttempts: -1},
			map[string]string{"R6-budget": "PASS", "R6-runs": "PASS", "R6-drain": "NM"}},
		{"count failed", ok, newRetentionReport(),
			map[string]string{"R6-budget": "PASS", "R6-runs": "PASS", "R6-drain": "NM"}},
		{"no job runs", nil, retentionReport{OldStart: 5, OldEnd: 4, DeletedAttempts: -1},
			map[string]string{"R6-budget": "NM", "R6-runs": "NM", "R6-drain": "PASS"}},
	}
	for _, c := range cases {
		got := gateByID(retentionGates(c.jobs, c.ret))
		for id, w := range c.want {
			if got[id] != w {
				t.Errorf("%s: %s = %s, want %s", c.name, id, got[id], w)
			}
		}
	}
}

// TestSoak2Offline classifies the latest pg_stat_statements snapshot (the largest t) of the committed soak2 results (no database). The
// numbers are logged for the PR; the assertions only protect the rules.
func TestSoak2Offline(t *testing.T) {
	f, err := os.Open("../../docs/load/results/2026-12-29-soak2/samples.jsonl.gz")
	if err != nil {
		t.Skip("soak2 samples not present")
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	type key struct {
		q   int64
		u   string
		top bool
	}
	last := map[key]rawStatement{}
	lastT := map[key]float64{}
	maxT := 0.0
	sc := bufio.NewScanner(zr)
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	for sc.Scan() {
		var d struct {
			K string `json:"k"`
			R struct {
				Q     int64   `json:"q"`
				Top   bool    `json:"top"`
				U     string  `json:"u"`
				Calls int64   `json:"calls"`
				TE    float64 `json:"te"`
				Rows  int64   `json:"rows"`
				QT    string  `json:"qt"`
			} `json:"r"`
			T float64 `json:"t"`
		}
		if json.Unmarshal(sc.Bytes(), &d) != nil || d.K != "pgss" || !d.R.Top { // top level only, as readStatements does
			continue
		}
		mean := 0.0
		if d.R.Calls > 0 {
			mean = d.R.TE / float64(d.R.Calls)
		}
		maxT = max(maxT, d.T)
		k := key{d.R.Q, d.R.U, d.R.Top}
		lastT[k] = d.T
		last[k] = rawStatement{Query: d.R.QT, Calls: d.R.Calls, MeanMS: mean, Rows: d.R.Rows, TotalMS: d.R.TE}
	}
	// Only the latest snapshot (largest t): rows that vanished after a pg_stat_statements reset must not be merged in.
	var raw []rawStatement
	for k, s := range last {
		if lastT[k] == maxT {
			raw = append(raw, s)
		}
	}
	r := splitStatements(raw, 8)
	for _, s := range r.Top {
		t.Logf("counted %-12s mean %8.2f ms total %7.1f s calls %9d  %.90s", s.Class, s.MeanMS, s.TotalMS/1000, s.Calls, s.Query)
	}
	t.Logf("read %d statements; classes %+v", r.Examined, r.Class)
	t.Logf("%s", requestStatementGate(r, true).Observed)
	for _, s := range r.Top {
		if strings.HasPrefix(s.Query, "DELETE FROM cronhub.") {
			t.Errorf("retention statement counted: %s", s.Query)
		}
	}
}

func TestPluginRoleWarningAndMerge(t *testing.T) {
	raw := []rawStatement{
		{Query: "SELECT a FROM cronhub.x", Calls: 10, MeanMS: 1, MaxMS: 5, TotalMS: 10, Role: "webkit"},
		{Query: "SELECT  a FROM cronhub.x", Calls: 30, MeanMS: 3, MaxMS: 12000, TotalMS: 90, Role: "webkit_plugin_cronhub"},
		{Query: "SELECT b FROM cronhub.y", Calls: 1, MeanMS: 1, MaxMS: 20000, TotalMS: 1, Role: "webkit"},
	}
	r := splitStatements(raw, 8)
	if len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0], "webkit_plugin_cronhub") {
		t.Fatalf("warnings %v", r.Warnings)
	}
	if len(r.Top) != 2 || r.Top[0].Calls != 40 || r.Top[0].MeanMS != 2.5 {
		t.Fatalf("merged %+v", r.Top)
	}
}
