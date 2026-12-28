package main

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Statement classes for gate R5 (owner decision 2026-12-27: R5 judges the statements that serve requests, not the
// background jobs of the plugin and not the harness that measures it).
//
// The verdict is fail-closed. A statement leaves R5 only if it matches an explicit exclusion rule below (class
// background or harness, each rule names its source). Everything else is counted: a rule of the request table only
// labels it, an unmatched statement is labelled "unclassified" and is counted too, so a new slow request statement can
// never be hidden by a missing rule. What was excluded (count and total time per class and per rule) is printed with
// the result.
const (
	classRequest      = "request"
	classBackground   = "background"
	classHarness      = "harness"
	classUnclassified = "unclassified"
)

// stmtRule matches the whitespace-normalised statement text. All of `all` must occur, and `prefix` (if set) must be its start.
type stmtRule struct {
	class  string
	source string // job or harness component that issues the statement; the label of the request path for request rules
	prefix string
	all    []string
}

func (r stmtRule) match(q string) bool {
	if r.prefix != "" && !strings.HasPrefix(q, r.prefix) {
		return false
	}
	for _, s := range r.all {
		if !strings.Contains(q, s) {
			return false
		}
	}
	return true
}

// stmtRules are tried in order: harness, background, request. The texts are the ones pg_stat_statements shows
// (constants replaced by $n).
var stmtRules = []stmtRule{
	// Harness: the sampler/collector and the loadgen itself. None of these is issued by the plugin or by Webkit. All
	// rules are prefixes of the text pg_stat_statements shows.
	{class: classHarness, source: "loadgen: audit queue, chain and WAL samples", prefix: "SELECT /* loadgen-audit */ "},
	{class: classHarness, source: "soak-collector: gauges (relations, activity, db, wal, bgwriter, audit, proofs)", prefix: "SELECT row_to_json(x) FROM (SELECT "},
	{class: classHarness, source: "soak-collector / sampler: pg_stat_activity and pg_stat_statements snapshots", prefix: "SELECT json_build_object($1,$2,$3,json_build_object("},
	{class: classHarness, source: "soak-collector: pgstattuple/pgstatindex", prefix: "SELECT $1||n.nspname||"},
	{class: classHarness, source: "loadgen dbSampler: connections", prefix: "SELECT count(*) FROM pg_stat_activity WHERE datname="},
	{class: classHarness, source: "soak-collector: retention counter (old rows)", prefix: "SELECT (SELECT count(*) FROM cronhub.job_executions WHERE created_at <"},
	{class: classHarness, source: "soak-collector: row counts and oldest row", prefix: "SELECT count(*), coalesce(extract($1 FROM now()-min("},
	{class: classHarness, source: "soak-collector: row counts and oldest row", prefix: "SELECT count(*), $1 FROM cronhub."},
	{class: classHarness, source: "soak-collector: core job log", prefix: "SELECT id, name, status, created_at, run_at, started_at, finished_at, attempt, round("},
	{class: classHarness, source: "loadgen dbSampler: runners with two live leases", prefix: "SELECT count(*) FROM (SELECT t.runner_id FROM cronhub.execution_attempts a JOIN cronhub.execution_targets t ON t.id=a.target_id WHERE a.status IN"},
	{class: classHarness, source: "loadgen: old-history counts (window start/end, seed-old)", prefix: "SELECT count(*) FROM cronhub.execution_attempts WHERE finished_at < now() - interval"},
	{class: classHarness, source: "loadgen: ledger reconciliation (core job runs)", prefix: "SELECT name, status, count(*), coalesce(percentile_cont("},
	// The seed statement runs as superuser with statement_timeout = 0 (seedold.go); its text is long, hence the two anchors.
	{class: classHarness, source: "loadgen: seed-old-attempts", prefix: "WITH ticks AS ( SELECT j.id AS job_id, j.scope_id, j.env, j.active_revision_id AS revision_id, g.t, r.target_ids", all: []string{"INSERT INTO cronhub.job_executions"}},

	// Background: statements of the plugin's periodic jobs (core.jobs names cronhub.*), not of a request.
	{class: classBackground, source: "cronhub.archive_reconcile: ledger retention, candidates", prefix: "SELECT c.id, c.created_at, (SELECT count(*) FROM cronhub.execution_targets t JOIN cronhub.execution_attempts a"},
	{class: classBackground, source: "cronhub.archive_reconcile: ledger retention, slices", prefix: "SELECT t.id, count(a.id) FROM cronhub.execution_targets t LEFT JOIN cronhub.execution_attempts a"},
	{class: classBackground, source: "cronhub.archive_reconcile: ledger retention, children", prefix: "SELECT id FROM cronhub.execution_attempts WHERE target_id = ANY($1)"},
	{class: classBackground, source: "cronhub.archive_reconcile: ledger retention, children", prefix: "SELECT id FROM cronhub.execution_targets WHERE execution_id = ANY($1)"},
	{class: classBackground, source: "cronhub.archive_reconcile: ledger retention, batch delete", prefix: "DELETE FROM cronhub.attempt_lease_renewals WHERE attempt_id = ANY($1)"},
	{class: classBackground, source: "cronhub.archive_reconcile: ledger retention, batch delete", prefix: "DELETE FROM cronhub.online_claims WHERE attempt_id = ANY($1)"},
	{class: classBackground, source: "cronhub.archive_reconcile: ledger retention, batch delete", prefix: "DELETE FROM cronhub.attempt_results WHERE attempt_id = ANY($1)"},
	{class: classBackground, source: "cronhub.archive_reconcile: ledger retention, batch delete", prefix: "DELETE FROM cronhub.attempt_log_chunks WHERE attempt_id = ANY($1)"},
	{class: classBackground, source: "cronhub.archive_reconcile: ledger retention, batch delete", prefix: "DELETE FROM cronhub.execution_events WHERE attempt_id = ANY($1)"},
	{class: classBackground, source: "cronhub.archive_reconcile: ledger retention, batch delete", prefix: "DELETE FROM cronhub.execution_attempts WHERE id = ANY($1)"},
	{class: classBackground, source: "cronhub.archive_reconcile: ledger retention, batch delete", prefix: "DELETE FROM cronhub.execution_targets WHERE id = ANY($1)"},
	{class: classBackground, source: "cronhub.archive_reconcile: ledger retention, batch delete", prefix: "DELETE FROM cronhub.job_executions WHERE id = ANY($1)"},
	{class: classBackground, source: "cronhub.archive_reconcile: renewal sweep", prefix: "WITH doomed AS", all: []string{"cronhub.attempt_lease_renewals"}},
	// Only the prune statements of the incident pass (incidents.go): endEventsSQL (DELETE ... incident_events e USING)
	// also runs in the result API (MirrorFinished), so it stays counted.
	{class: classBackground, source: "cronhub.incidents: incident pass prune", prefix: "DELETE FROM cronhub.incident_events WHERE finished_at <= $1"},
	{class: classBackground, source: "cronhub.incidents: incident pass prune", prefix: "DELETE FROM cronhub.incident_pair_state WHERE last_success_at <= $1"},
	{class: classBackground, source: "cronhub.incidents: incident pass", prefix: "WITH wins AS (", all: []string{"cronhub.execution_attempts"}},
	{class: classBackground, source: "cronhub.incidents: incident pass", prefix: "WITH ev AS (", all: []string{"cronhub.incident"}},

	// Request path (label only; see the note on top). Machine API and UI routes.
	{class: classRequest, source: "machine API: credential check", prefix: "SELECT core_api.machine_require("},
	{class: classRequest, source: "machine API: credential check", prefix: "WITH c AS MATERIALIZED (SELECT c.plugin_id,c.runner_id"},
	{class: classRequest, source: "machine API: runner binding", prefix: "SELECT r.scope_id,r.env,b.service_account_id,b.generation FROM cronhub.runners r"},
	{class: classRequest, source: "machine API: claim", prefix: "WITH mine AS MATERIALIZED ("},
	{class: classRequest, source: "machine API: heartbeat", prefix: "UPDATE cronhub.runners SET last_seen_at"},
	{class: classRequest, source: "machine API: heartbeat", prefix: "UPDATE cronhub.runner_bindings SET catalog"},
	{class: classRequest, source: "machine API: start/renew/check/result", prefix: "UPDATE cronhub.execution_attempts SET"},
	{class: classRequest, source: "machine API: start/renew/check/result", prefix: "INSERT INTO cronhub.execution_events"},
	{class: classRequest, source: "machine API: start/renew/check/result", prefix: "INSERT INTO cronhub.attempt_results"},
	{class: classRequest, source: "machine API: start/renew/check/result", prefix: "INSERT INTO cronhub.attempt_lease_renewals"},
	{class: classRequest, source: "machine API: start/renew/check/result", prefix: "INSERT INTO cronhub.online_claims"},
	{class: classRequest, source: "audit of a request", prefix: "SELECT core_api.audit_append("},
	{class: classRequest, source: "UI/API route: run detail", prefix: "SELECT (SELECT to_jsonb(x) FROM (SELECT e.id,e.job_id"},
	{class: classRequest, source: "UI/API route: job detail", prefix: "SELECT (SELECT to_jsonb(x) FROM (SELECT j.id,j.scope_id"},
	{class: classRequest, source: "UI/API route: overview", prefix: "SELECT jsonb_build_object( 'generated_at'"},
	{class: classRequest, source: "UI/API route: human permission check", prefix: "SELECT core_api.human_require("},
}

// classifyStatement returns the class and the source (rule) of a statement text.
func classifyStatement(q string) (class, source string) {
	q = strings.Join(strings.Fields(q), " ")
	for _, r := range stmtRules {
		if r.match(q) {
			return r.class, r.source
		}
	}
	return classUnclassified, ""
}

// rawStatement is a pg_stat_statements row before classification.
type rawStatement struct {
	Query   string  `json:"query"`
	Calls   int64   `json:"calls"`
	MeanMS  float64 `json:"mean_ms"`
	MaxMS   float64 `json:"max_ms"`
	Rows    int64   `json:"rows"`
	TotalMS float64 `json:"total_ms"`
	Role    string  `json:"role,omitempty"` // pg_stat_statements userid::regrole; empty when not read
}

// classClass is what was removed from or kept in R5 for one class.
type classTotal struct {
	N       int     `json:"statements"`
	Calls   int64   `json:"calls"`
	TotalMS float64 `json:"total_ms"`
	WorstMS float64 `json:"worst_mean_ms"`
	MaxMS   float64 `json:"max_exec_ms"`
}

// statementReport is the result of splitting a pg_stat_statements read.
type statementReport struct {
	Top      []statement           // counted by R5: top 8 of request + unclassified by total time
	Class    map[string]classTotal // by class, over every statement read
	BySource map[string]classTotal // excluded statements by rule source
	Examined int
	// DeletedAttempts is the sum of rows of the retention batch DELETE on execution_attempts; -1 when not read.
	DeletedAttempts int64
	// Warnings are reported in the summary, they are not a gate.
	Warnings []string
}

// pluginRolePrefix is the role prefix of Webkit plugin backends; statementTimeoutMS the plugin pool's statement_timeout.
const (
	pluginRolePrefix   = "webkit_plugin_"
	statementTimeoutMS = 10000.0
)

const retentionAttemptDelete = "DELETE FROM cronhub.execution_attempts WHERE id = ANY($1)"

// splitStatements classifies and ranks. Counted statements are ordered by total time (mean x calls), the top n kept.
func splitStatements(raw []rawStatement, n int) statementReport {
	rep := statementReport{Class: map[string]classTotal{}, BySource: map[string]classTotal{}, Examined: len(raw), DeletedAttempts: -1}
	var counted []statement
	for _, r := range raw {
		if strings.HasPrefix(r.Role, pluginRolePrefix) && r.MaxMS >= statementTimeoutMS {
			rep.Warnings = append(rep.Warnings, fmt.Sprintf("plugin role %s: statement with max_exec_time %.0f ms (statement_timeout %.0f ms): %.100s", r.Role, r.MaxMS, statementTimeoutMS, strings.Join(strings.Fields(r.Query), " ")))
		}
	}
	for _, r := range mergeByText(raw) {
		class, src := classifyStatement(r.Query)
		if strings.HasPrefix(strings.Join(strings.Fields(r.Query), " "), retentionAttemptDelete) {
			rep.DeletedAttempts = max(rep.DeletedAttempts, 0) + r.Rows
		}
		add := func(m map[string]classTotal, k string) {
			t := m[k]
			t.N++
			t.Calls += r.Calls
			t.TotalMS += r.TotalMS
			t.WorstMS = max(t.WorstMS, r.MeanMS)
			t.MaxMS = max(t.MaxMS, r.MaxMS)
			m[k] = t
		}
		add(rep.Class, class)
		if class == classBackground || class == classHarness {
			add(rep.BySource, class+": "+src)
			continue
		}
		q := strings.Join(strings.Fields(r.Query), " ")
		if len(q) > 160 {
			q = q[:160]
		}
		counted = append(counted, statement{Query: q, Calls: r.Calls, MeanMS: r.MeanMS, MaxMS: r.MaxMS, Class: class, TotalMS: r.TotalMS})
	}
	sort.SliceStable(counted, func(i, j int) bool { return counted[i].TotalMS > counted[j].TotalMS })
	if len(counted) > n {
		counted = counted[:n]
	}
	rep.Top = counted
	return rep
}

// mergeByText joins the rows of one statement text (pg_stat_statements keeps one row per role and database): calls and
// time add up, the mean is recomputed, the maximum is the largest.
func mergeByText(raw []rawStatement) []rawStatement {
	idx := map[string]int{}
	var out []rawStatement
	for _, r := range raw {
		k := strings.Join(strings.Fields(r.Query), " ")
		i, ok := idx[k]
		if !ok {
			idx[k] = len(out)
			out = append(out, r)
			continue
		}
		m := &out[i]
		m.Calls += r.Calls
		m.Rows += r.Rows
		m.TotalMS += r.TotalMS
		m.MaxMS = max(m.MaxMS, r.MaxMS)
		if m.Calls > 0 {
			m.MeanMS = m.TotalMS / float64(m.Calls)
		}
	}
	return out
}

// excludedText is the part of the R5 result that says what was removed, so the filter cannot hide anything.
func (r statementReport) excludedText() string {
	var parts []string
	for _, c := range []string{classBackground, classHarness} {
		if t, ok := r.Class[c]; ok {
			parts = append(parts, fmt.Sprintf("%s %d statements %.1f s total (worst mean %.1f ms, max %.0f ms)", c, t.N, t.TotalMS/1000, t.WorstMS, t.MaxMS))
		} else {
			parts = append(parts, c+" 0 statements")
		}
	}
	if t, ok := r.Class[classUnclassified]; ok {
		parts = append(parts, fmt.Sprintf("unclassified but counted %d statements %.1f s total", t.N, t.TotalMS/1000))
	}
	return strings.Join(parts, "; ")
}

// readStatements reads the heaviest statements by total time. 400 rows keep the excluded totals meaningful; the
// text is cut at 800 characters, enough for every rule above. Only top-level statements are read when pg_stat_statements
// has the column (PG 14+), so a statement nested in a function (the checks inside core_api.machine_require) is not
// counted twice; the time of the calling statement includes it. The role is read for the report only: in the soak the
// collector and the loadgen use the same database role as the Webkit application, so a role cannot tell harness from
// request and the class does not depend on it.
func readStatements(ctx context.Context, db *pgxpool.Pool) ([]rawStatement, error) {
	top, err := one[bool](ctx, db, `SELECT EXISTS (SELECT 1 FROM pg_attribute WHERE attrelid = 'pg_stat_statements'::regclass AND attname = 'toplevel' AND NOT attisdropped)`)
	if err != nil {
		return nil, err
	}
	where := ""
	if top {
		where = "WHERE toplevel "
	}
	rows, err := db.Query(ctx, `SELECT left(regexp_replace(query, '\s+', ' ', 'g'), 800), calls, mean_exec_time, max_exec_time, rows, mean_exec_time * calls, userid::regrole::text FROM pg_stat_statements
 `+where+`ORDER BY mean_exec_time * calls DESC LIMIT 400`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []rawStatement
	for rows.Next() {
		var s rawStatement
		if err = rows.Scan(&s.Query, &s.Calls, &s.MeanMS, &s.MaxMS, &s.Rows, &s.TotalMS, &s.Role); err != nil {
			return out, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
