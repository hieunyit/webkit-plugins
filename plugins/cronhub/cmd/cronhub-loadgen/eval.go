package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type verdict string

const (
	vPass verdict = "PASS"
	vFail verdict = "FAIL"
	vNM   verdict = "NOT MEASURED"
)

type check struct {
	ID       string  `json:"id"`
	What     string  `json:"what"`
	Limit    string  `json:"limit"`
	Observed string  `json:"observed"`
	Verdict  verdict `json:"verdict"`
}

type summary struct {
	Failovers      []failoverStat                       `json:"failovers,omitempty"`
	Label          string                               `json:"label"`
	Version        string                               `json:"loadgen_version"`
	WebkitRef      string                               `json:"webkit_ref"`
	PluginSHA      string                               `json:"plugin_sha"`
	Hosts          int                                  `json:"hosts"`
	Replicas       int                                  `json:"replicas"`
	Poll           string                               `json:"poll_seconds"`
	RunnerJitter   bool                                 `json:"runner_jitter"`
	Started        time.Time                            `json:"started"`
	MeasureAt      time.Time                            `json:"measure_from"`
	MeasureTo      time.Time                            `json:"measure_to"`
	Ended          time.Time                            `json:"ended"`
	Drained        bool                                 `json:"drained"`
	Events         []chaosEvent                         `json:"chaos_events"`
	Client         map[string]int64                     `json:"client_counters"`
	Results        map[string]int64                     `json:"results_reported_by_status"`
	Latency        map[string]map[string]latencySummary `json:"latency_by_op_and_class"`
	Codes          map[string]map[string]map[string]int `json:"responses_by_op_class_code"`
	Ledger         *ledgerReport                        `json:"ledger"`
	Resources      []resourceStat                       `json:"resources_measured_window"`
	Resources2     []resourceStat                       `json:"resources_since_last_restart,omitempty"`
	Violations     []string                             `json:"client_violations"`
	Checks         []check                              `json:"checks"`
	MaxConns       int64                                `json:"max_pg_connections"`
	MaxConnCfg     int64                                `json:"pg_max_connections"`
	LogHits        map[string]int                       `json:"log_hits"`
	Audit          *auditReport                         `json:"audit,omitempty"`
	pass, fail, nm int
}

func add(s *summary, id, what, limit, observed string, ok *bool) {
	v := vNM
	if ok != nil {
		v = vPass
		if !*ok {
			v = vFail
		}
	}
	s.Checks = append(s.Checks, check{id, what, limit, observed, v})
	switch v {
	case vPass:
		s.pass++
	case vFail:
		s.fail++
	default:
		s.nm++
	}
}

func yes(b bool) *bool { return &b }

func logCount(compose []string, service string, patterns ...string) int {
	if len(compose) == 0 {
		return -1
	}
	args := append(append([]string{}, compose[1:]...), "logs", "--no-color", service)
	out, err := exec.Command(compose[0], args...).Output()
	if err != nil {
		return -1
	}
	n := 0
	for _, line := range strings.Split(strings.ToLower(string(out)), "\n") {
		for _, p := range patterns {
			if strings.Contains(line, p) {
				n++
				break
			}
		}
	}
	return n
}

func buildSummary(c *cfg, w *world, rep *ledgerReport, smp *sampler, events []chaosEvent, steps []chaosStep, start, from, to, end time.Time, maxConn int64, drained bool, db *pgxpool.Pool) *summary {
	s := &summary{Label: c.label, Version: version, WebkitRef: c.webkitRef, PluginSHA: c.pluginSHA, Hosts: c.hosts, Replicas: len(c.endpoints),
		Poll: c.poll.String(), RunnerJitter: c.runnerJitter, Started: start, MeasureAt: from, MeasureTo: to, Ended: end, Drained: drained, Events: events, Ledger: rep,
		Latency: map[string]map[string]latencySummary{}, Codes: map[string]map[string]map[string]int{},
		Client: map[string]int64{}, Results: map[string]int64{}, MaxConns: maxConn, LogHits: map[string]int{}}
	w.resultByStatus.Range(func(k, v any) bool { s.Results[k.(string)] = v.(interface{ Load() int64 }).Load(); return true })
	s.Client = map[string]int64{"requests_sent": w.requestsSent.Load(), "offers_claimed": w.claims.Load(), "simulated_executions": w.executed.Load(),
		"results_accepted": w.reported.Load(), "results_rejected_by_server": w.rejectedResults.Load(), "dropped_connections": w.drops.Load(),
		"cycle_backoffs": w.backoffs.Load(), "credential_renewed": w.credRenewed.Load(), "credential_renew_failed": w.credRenewFailed.Load(), "replica_failovers": w.failovers.Load(), "enrolled": w.enrolled.Load(),
		"probes": w.probes.Load(), "probes_refused": w.probesRefused.Load(), "probes_accepted": w.probesAccepted.Load()}
	w.mu.Lock()
	s.Violations = append([]string(nil), w.violationLog...)
	w.mu.Unlock()
	if v, err := one[string](context.Background(), db, `SHOW max_connections`); err == nil {
		fmt.Sscan(v, &s.MaxConnCfg)
	}

	// Recovery windows: from each stop/kill/restart until three minutes after the service is serving again.
	cl := classifier{burstEvery: 5}
	var lastRestartDone time.Time
	for i, ev := range events {
		if ev.Action == "start" {
			continue
		}
		upAt := ev.Done
		for _, later := range events[i+1:] {
			if later.Service == ev.Service && later.Action == "start" {
				upAt = later.Done
				break
			}
		}
		cl.recovery = append(cl.recovery, window{ev.At, upAt.Add(3 * time.Minute)})
		if upAt.After(lastRestartDone) {
			lastRestartDone = upAt
		}
	}
	for _, op := range w.rec.ops() {
		samples := w.rec.get(op)
		s.Latency[op] = map[string]latencySummary{}
		s.Codes[op] = map[string]map[string]int{}
		for _, k := range []class{classNormal, classBurst, classRecovery} {
			s.Latency[op][string(k)] = summarize(samples, from, to, cl, k)
			s.Codes[op][string(k)] = codeCounts(samples, from, to, cl, k)
		}
	}
	s.Resources = smp.stats(from, to)
	growthFrom := from
	if !lastRestartDone.IsZero() && lastRestartDone.Add(3*time.Minute).After(from) {
		growthFrom = lastRestartDone.Add(3 * time.Minute)
	}
	if growthFrom.Before(to.Add(-10 * time.Minute)) {
		s.Resources2 = smp.stats(growthFrom, to)
	}
	for _, svc := range []string{"webkit", "webkit2", "db"} {
		s.LogHits["panic:"+svc] = logCount(c.compose, svc, "panic:", "fatal error")
	}
	s.LogHits["deadlock:db"] = logCount(c.compose, "db", "deadlock detected")
	s.LogHits["lock_timeout:db"] = logCount(c.compose, "db", "canceling statement due to lock timeout")

	s.Failovers = failoverStats(w, events)
	evaluate(s, c, steps)
	return s
}

func lat(s *summary, op string, k class) latencySummary { return s.Latency[op][string(k)] }

func mergeLat(s *summary, ops []string, k class) latencySummary {
	// The p95 of a union is approximated by the worst p95 of its members (conservative).
	var out latencySummary
	for _, op := range ops {
		l := lat(s, op, k)
		out.N += l.N
		out.Errors += l.Errors
		if l.P95 > out.P95 {
			out.P95 = l.P95
		}
		if l.Max > out.Max {
			out.Max = l.Max
		}
		if l.P999 > out.P999 {
			out.P999 = l.P999
		}
	}
	return out
}

func evaluate(s *summary, c *cfg, steps []chaosStep) {
	rep := s.Ledger
	chaos := len(steps) > 0
	big := c.hosts >= 500
	add(s, "C1", "processed == requested (every attempt of every tick is final or unknown)", "0 non-final; attempts == targets",
		fmt.Sprintf("targets=%d attempts=%d non-final=%d extra-attempts=%d drained=%v by-status=%v", rep.RequestedTargets, rep.Attempts, rep.NonFinal, rep.ExtraAttempts, s.Drained, rep.ByStatus),
		yes(rep.RequestedTargets == rep.Attempts && rep.NonFinal == 0 && rep.ExtraAttempts == 0 && s.Drained && rep.Attempts > 0))
	add(s, "C2", "no duplicate execution (ticks, targets, running events, client starts)", "0",
		fmt.Sprintf("dup-ticks=%d dup-targets=%d multi-running=%d client-violations=%d", rep.DuplicateTicks, rep.DuplicateTargets, rep.MultiRunning, len(s.Violations)),
		yes(rep.DuplicateTicks == 0 && rep.DuplicateTargets == 0 && rep.MultiRunning == 0 && len(s.Violations) == 0))
	add(s, "C3", "no lease double owner", "0",
		fmt.Sprintf("multi-claim=%d unreleased-assignments>1=%d overlapping-assignments=%d max-hosts-with-2-live-leases(sampled/5s)=%d", rep.MultiClaim, rep.AssignmentsMulti, rep.AssignmentOverlap, rep.MaxLiveLeases),
		yes(rep.MultiClaim == 0 && rep.AssignmentsMulti == 0 && rep.AssignmentOverlap == 0 && rep.MaxLiveLeases == 0))
	add(s, "C4", "no wrong target: cross-host probes always refused", "0 accepted, probes > 0",
		fmt.Sprintf("probes=%d refused=%d accepted=%d inconclusive(5xx, timeout)=%d", w0(s, "probes"), w0(s, "probes_refused"), w0(s, "probes_accepted"), w0(s, "probes")-w0(s, "probes_refused")-w0(s, "probes_accepted")),
		yes(w0(s, "probes_refused") > 0 && w0(s, "probes_accepted") == 0))
	missing, worst := 0, 0
	for _, g := range rep.TickGaps {
		if g.Missing < 0 {
			missing += 1000
			worst = 1000
		} else {
			missing += g.Missing
			worst = max(worst, g.Missing)
		}
	}
	limit := "0 absent minutes"
	ok := missing == 0
	stops := false
	for _, st := range steps {
		stops = stops || st.Action == "kill" || st.Action == "stop" || st.Action == "restart"
	}
	if stops {
		limit, ok = "<= 1 absent minute per job (replica stop)", worst <= 1
	}
	add(s, "C5", "tick coverage: every scheduled (job, minute) has an execution", limit, fmt.Sprintf("jobs-with-gaps=%d total-missing=%d worst-per-job=%d gaps=%v", len(rep.TickGaps), missing, worst, firstGaps(rep.TickGaps)), yes(ok))
	if rep.DropAttempts == 0 {
		add(s, "C6", "dropped attempts end unknown", "all unknown", "no attempt was dropped in this run", nil)
	} else {
		add(s, "C6", "dropped attempts end unknown, no retry", "all unknown, 0 extra attempts",
			fmt.Sprintf("dropped=%d not-unknown=%d extra-attempts=%d", rep.DropAttempts, rep.DropNotUnknown, rep.ExtraAttempts), yes(rep.DropNotUnknown == 0 && rep.ExtraAttempts == 0))
	}

	// Latency.
	type lim struct{ normal, burst, recov float64 }
	groups := []struct {
		id, name string
		ops      []string
		l        lim
	}{
		{"L1", "claim", []string{"claim"}, lim{250, 1000, 2000}},
		{"L2", "heartbeat", []string{"heartbeat"}, lim{250, 1000, 2000}},
		{"L3", "start/renew/check", []string{"start", "renew", "check"}, lim{300, 1000, 2000}},
		{"L4", "result", []string{"result"}, lim{300, 1000, 2000}},
	}
	for _, g := range groups {
		for _, k := range []struct {
			c class
			m float64
		}{{classNormal, g.l.normal}, {classBurst, g.l.burst}, {classRecovery, g.l.recov}} {
			m := mergeLat(s, g.ops, k.c)
			id := fmt.Sprintf("%s-%s", g.id, k.c)
			if m.N == 0 || (k.c == classRecovery && !chaos) {
				add(s, id, g.name+" p95 "+string(k.c), fmt.Sprintf("<= %.0f ms", k.m), "no samples", nil)
				continue
			}
			add(s, id, g.name+" p95 "+string(k.c), fmt.Sprintf("<= %.0f ms", k.m), fmt.Sprintf("p95=%.0f ms p99.9=%.0f max=%.0f n=%d errors=%d", m.P95, m.P999, m.Max, m.N, m.Errors), yes(m.P95 <= k.m))
		}
		m := mergeLat(s, g.ops, classNormal)
		if m.N > 0 {
			add(s, g.id+"-max", g.name+" worst request in normal class below the 8 s timeout", "< 8000 ms", fmt.Sprintf("max=%.0f ms", m.Max), yes(m.Max < 8000))
		}
	}
	for _, u := range []struct {
		id, op string
		ms     float64
	}{{"U1", "ui_jobs", 200}, {"U2", "ui_runs", 300}, {"U3", "ui_overview", 500}} {
		for _, k := range []class{classNormal, classBurst} {
			l := lat(s, u.op, k)
			if l.N == 0 {
				add(s, u.id+"-"+string(k), u.op+" p95 "+string(k), fmt.Sprintf("<= %.0f ms", u.ms), "no samples", nil)
				continue
			}
			add(s, u.id+"-"+string(k), u.op+" p95 "+string(k), fmt.Sprintf("<= %.0f ms", u.ms), fmt.Sprintf("p95=%.0f ms max=%.0f n=%d errors=%d", l.P95, l.Max, l.N, l.Errors), yes(l.P95 <= u.ms))
		}
	}

	// Drain and throughput.
	drainMax := 30.0
	if big {
		drainMax = 60
	}
	bd := rep.QueueDrain["burst"]
	if bd.N == 0 {
		add(s, "D1", "burst queue drain (last claim of a synchronized tick, fast hosts)", fmt.Sprintf("<= %.0f s", drainMax), "no burst tick measured", nil)
	} else {
		add(s, "D1", "burst queue drain (last claim of a synchronized tick, fast hosts)", fmt.Sprintf("<= %.0f s", drainMax),
			fmt.Sprintf("ticks=%d p50=%.1fs p95=%.1fs max=%.1fs (claim delay p95=%.1fs; tick to execution created p95=%.1fs)", bd.N, bd.P50, bd.P95, bd.Max, rep.ClaimDelay["burst"].P95, rep.TickToCreate.P95), yes(bd.Max <= drainMax))
	}
	cm := rep.ClaimedInMinute
	claimed, expected := toI(cm["claimed_or_run"]), toI(cm["attempts_of_fast_hosts"])
	if expected == 0 {
		add(s, "D2", "Central attempts of fast hosts claimed inside their minute", ">= 99.5 %", "no attempts", nil)
	} else {
		share := float64(claimed) / float64(expected) * 100
		add(s, "D2", "Central attempts of fast hosts claimed inside their minute", ">= 99.5 %", fmt.Sprintf("%.2f %% (%d of %d; the rest are missed/skipped_overlap, overlap is expected for hosts that also run a slow job)", share, claimed, expected), yes(share >= 99.5))
	}
	if rep.DropAttempts == 0 {
		add(s, "D3", "dropped attempt reads unknown within lease + 90 s", "<= 210 s", "no drop", nil)
	} else {
		add(s, "D3", "dropped attempt reads unknown within lease + 90 s", "<= 210 s after start", fmt.Sprintf("n=%d p50=%.0fs p95=%.0fs max=%.0fs", rep.UnknownLatency.N, rep.UnknownLatency.P50, rep.UnknownLatency.P95, rep.UnknownLatency.Max), yes(rep.UnknownLatency.N > 0 && rep.UnknownLatency.Max <= 210))
	}
	var req, timeouts, s5xx, s429, s401 int
	other := map[string]int{}
	for _, op := range []string{"claim", "heartbeat", "start", "renew", "check", "result"} {
		for _, k := range []class{classNormal, classBurst} {
			for code, n := range s.Codes[op][string(k)] {
				req += n
				switch {
				case code == "timeout":
					timeouts += n
				case code == "transport":
					s5xx += n // a refused or reset connection outside a chaos window is a server-side failure
				case strings.HasPrefix(code, "5"):
					s5xx += n
				case strings.HasPrefix(code, "429"):
					s429 += n
				case strings.HasPrefix(code, "401"), strings.HasPrefix(code, "403"):
					s401 += n
				case code != "2xx":
					other[op+" "+code] += n
				}
			}
		}
	}
	toLimit := "0"
	toOK := timeouts == 0
	if big {
		toLimit, toOK = "<= 0.1 % of requests", float64(timeouts) <= 0.001*float64(max(req, 1))
	}
	add(s, "D4", "client timeouts (8 s) in normal and burst classes", toLimit, fmt.Sprintf("%d of %d requests", timeouts, req), yes(toOK))
	add(s, "D5", "5xx and transport failures, and 429 (plugin rate limit), in normal and burst classes", "0 / 0", fmt.Sprintf("5xx+transport=%d 429=%d", s5xx, s429), yes(s5xx == 0 && s429 == 0))
	uiErr := 0
	for _, op := range []string{"ui_jobs", "ui_runs", "ui_overview"} {
		for _, k := range []class{classNormal, classBurst, classRecovery} {
			for code, n := range s.Codes[op][string(k)] {
				if code != "2xx" && !(k == classRecovery) {
					uiErr += n
				}
			}
		}
	}
	add(s, "D6", "401/403 outside the designed probe, and failing admin (UI) requests", "0 / 0", fmt.Sprintf("401/403=%d ui-errors=%d", s401, uiErr), yes(s401 == 0 && uiErr == 0))
	var odd []string
	for k, n := range other {
		odd = append(odd, fmt.Sprintf("%s x%d", k, n))
	}
	sort.Strings(odd)
	oddOK := true
	for k := range other {
		if !strings.Contains(k, " 409") && !strings.Contains(k, " 404") {
			oddOK = false
		}
	}
	add(s, "D7", "rejections by code are explained (409/404 with a stable code)", "no other code", fmt.Sprintf("%v", odd), yes(oddOK))

	// Resources: only the Webkit replicas and the database.
	for _, r := range s.Resources {
		name := r.Container
		switch {
		case strings.Contains(name, "webkit") && !strings.Contains(name, "runner"):
			cpuMean, cpuP95, rss := 50.0, 0.0, 1024.0
			if big {
				cpuMean, cpuP95 = 150, 300
			}
			lm := fmt.Sprintf("mean <= %.0f %%", cpuMean)
			ok := r.CPUMean <= cpuMean
			if big {
				lm += fmt.Sprintf(", p95 <= %.0f %%", cpuP95)
				ok = ok && r.CPUP95 <= cpuP95
			}
			add(s, "R1-"+name, name+" CPU", lm, fmt.Sprintf("mean=%.0f%% p95=%.0f%% max=%.0f%% n=%d", r.CPUMean, r.CPUP95, r.CPUMax, r.N), yes(ok))
			if big {
				add(s, "R2-"+name, name+" RSS", fmt.Sprintf("<= %.0f MiB", rss), fmt.Sprintf("max=%.0f MiB", r.RSSMax), yes(r.RSSMax <= rss))
			} else {
				add(s, "R2-"+name, name+" RSS (reported; the 1 GiB gate applies at 1 000 hosts)", "-", fmt.Sprintf("max=%.0f MiB", r.RSSMax), nil)
			}
		case strings.HasSuffix(strings.TrimSuffix(name, "-1"), "-db"):
			lm := 60.0
			if big {
				lm = 200
			}
			add(s, "R3-cpu", name+" CPU mean", fmt.Sprintf("<= %.0f %%", lm), fmt.Sprintf("mean=%.0f%% p95=%.0f%% max=%.0f%% n=%d rss-max=%.0f MiB", r.CPUMean, r.CPUP95, r.CPUMax, r.N, r.RSSMax), yes(r.CPUMean <= lm))
		}
	}
	growthStats := s.Resources2
	if len(growthStats) == 0 {
		add(s, "R2-growth", "Webkit RSS growth after the last restart", "<= 25 %", "observation window shorter than 10 minutes", nil)
	}
	for _, r := range growthStats {
		if strings.Contains(r.Container, "webkit") && !strings.Contains(r.Container, "runner") {
			add(s, "R2-growth-"+r.Container, r.Container+" RSS growth from end of last restart (+3 min) to end of window", "<= 25 %", fmt.Sprintf("%.1f %% (%.0f -> %.0f MiB)", r.Growth, r.RSSStart, r.RSSEnd), yes(r.Growth <= 25))
		}
	}
	if s.MaxConnCfg > 0 {
		add(s, "R3-conns", "PostgreSQL connections", "<= 80 % of max_connections", fmt.Sprintf("max=%d of %d", s.MaxConns, s.MaxConnCfg), yes(float64(s.MaxConns) <= 0.8*float64(s.MaxConnCfg)))
	}
	panics := s.LogHits["panic:webkit"] + max(s.LogHits["panic:webkit2"], 0)
	add(s, "R4", "no panic in Webkit logs, no deadlock and no lock timeout in PostgreSQL", "0",
		fmt.Sprintf("panics=%d deadlock-log=%d pg_stat_database-deadlocks=%d lock-timeouts=%d", panics, s.LogHits["deadlock:db"], rep.Deadlocks, s.LogHits["lock_timeout:db"]),
		yes(panics <= 0 && s.LogHits["deadlock:db"] <= 0 && rep.Deadlocks == 0 && s.LogHits["lock_timeout:db"] <= 0))
	for _, g := range append([]gateRow{requestStatementGate(rep.statementReport(), rep.StatementsRead > 0)}, retentionGates(rep.CoreJobs, rep.Retention)...) {
		add(s, g.ID, g.What, g.Limit, g.Observed, g.OK)
	}
	// Single owner of the periodic jobs across replicas.
	add(s, "H3", "scheduler and incident pass single-owner: no minute with two runs of one cronhub job", "0", fmt.Sprintf("duplicate (job, minute) pairs=%d; core job runs=%v", rep.CoreJobDuplicates, rep.CoreJobs), yes(rep.CoreJobDuplicates == 0))
	if len(c.endpoints) > 1 {
		renew4xx := 0
		for _, k := range []class{classNormal, classBurst, classRecovery} {
			for code, n := range s.Codes["renew"][string(k)] {
				if strings.HasPrefix(code, "4") {
					renew4xx += n
				}
			}
		}
		add(s, "H4", "lease renewals through either replica are accepted (no lease_revoked for a live task)", "0 renewal 4xx", fmt.Sprintf("renew 4xx=%d", renew4xx), yes(renew4xx == 0))
	}
	for _, f := range s.Failovers {
		add(s, "H2", "hosts of a killed replica resume on the survivor within 30 s (survivor's successful claim+heartbeat rate x1.7 or more)", ">= 1.7 x the pre-kill rate",
			fmt.Sprintf("%s killed at %s: %.1f -> %.1f req/s (x%.2f)", f.Killed, f.At, f.PreRate, f.PostRate, f.PostRate/max(f.PreRate, 0.001)), yes(f.PostRate >= 1.7*f.PreRate))
	}
	for _, ev := range s.Events {
		if ev.Err != "" {
			add(s, "CHAOS", "chaos step "+ev.Action+" "+ev.Service, "no error", ev.Err, yes(false))
		}
	}
}

// failoverStat compares the successful claim and heartbeat rate the surviving replica serves before a replica is killed
// with the rate between 30 s and 90 s after: hosts that failed over double it (each replica carried half the fleet).
type failoverStat struct {
	Killed   string  `json:"killed"`
	At       string  `json:"at"`
	PreRate  float64 `json:"pre_rate_per_s"`
	PostRate float64 `json:"post_rate_per_s"`
}

func failoverStats(w *world, events []chaosEvent) []failoverStat {
	var out []failoverStat
	for i, ev := range events {
		if ev.Action != "kill" && ev.Action != "stop" {
			continue
		}
		killed := 0
		if ev.Service == "webkit2" {
			killed = 1
		}
		survivor := uint8(1 - killed)
		endPost := ev.Done.Add(90 * time.Second)
		for _, later := range events[i+1:] {
			if later.Action == "start" && later.Service == ev.Service && later.At.Before(endPost) {
				endPost = later.At
			}
		}
		count := func(from, to time.Time) float64 {
			n := 0
			for _, op := range []string{"claim", "heartbeat"} {
				for _, sm := range w.rec.get(op) {
					if sm.ep == survivor && (sm.status == 200 || sm.status == 204) && sm.at >= from.UnixMilli() && sm.at < to.UnixMilli() {
						n++
					}
				}
			}
			return float64(n) / to.Sub(from).Seconds()
		}
		postFrom := ev.Done.Add(30 * time.Second)
		if !endPost.After(postFrom) {
			continue
		}
		out = append(out, failoverStat{Killed: ev.Service, At: ev.At.UTC().Format("15:04:05"), PreRate: count(ev.At.Add(-60*time.Second), ev.At), PostRate: count(postFrom, endPost)})
	}
	return out
}

func w0(s *summary, k string) int64 { return s.Client[k] }

func toI(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int:
		return int64(x)
	}
	return 0
}

func firstGaps(g []tickGap) []tickGap {
	if len(g) > 5 {
		return g[:5]
	}
	return g
}

func writeOutputs(c *cfg, s *summary, w *world, smp *sampler) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(c.out, "summary.json"), data, 0o644); err != nil {
		return err
	}
	if err = smp.writeCSV(filepath.Join(c.out, "resources.csv")); err != nil {
		return err
	}
	if err = writeRenewals(c.out, w); err != nil {
		return err
	}
	if len(s.Ledger.ByMinute) > 0 {
		var lb strings.Builder
		lb.WriteString("minute_utc,fast_attempts,claimed_or_run,missed,skipped_overlap,max_claim_delay_s\n")
		for _, m := range s.Ledger.ByMinute {
			fmt.Fprintf(&lb, "%s,%d,%d,%d,%d,%.2f\n", m.Minute.UTC().Format("2006-01-02T15:04"), m.Expected, m.ClaimedOrRun, m.Missed, m.Skipped, m.MaxClaimDelay)
		}
		if err = os.WriteFile(filepath.Join(c.out, "ledger-by-minute.csv"), []byte(lb.String()), 0o644); err != nil {
			return err
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# %s: %d hosts, %d replica(s), poll %s\n\nWindow %s .. %s (UTC). loadgen %s, plugin %s, Webkit %s.\n\n", s.Label, s.Hosts, s.Replicas, s.Poll,
		s.MeasureAt.UTC().Format("15:04:05"), s.MeasureTo.UTC().Format("15:04:05"), s.Version, s.PluginSHA, s.WebkitRef)
	fmt.Fprintf(&b, "%d passed, %d failed, %d not measured.\n\n| ID | What | Limit | Observed | Verdict |\n|---|---|---|---|---|\n", s.pass, s.fail, s.nm)
	for _, ck := range s.Checks {
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n", ck.ID, ck.What, ck.Limit, strings.ReplaceAll(ck.Observed, "|", "/"), ck.Verdict)
	}
	b.WriteString("\n## Client counters\n\n")
	keys := make([]string, 0, len(s.Client))
	for k := range s.Client {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(&b, "- %s: %d\n", k, s.Client[k])
	}
	fmt.Fprintf(&b, "- results by status: %v\n", s.Results)
	fmt.Fprintf(&b, "- incidents by kind: %v\n", s.Ledger.Incidents)
	b.WriteString("\n## Latency (ms) by operation and class\n\n| op | class | n | errors | p50 | p95 | p99 | p99.9 | max |\n|---|---|---|---|---|---|---|---|---|\n")
	ops := make([]string, 0, len(s.Latency))
	for op := range s.Latency {
		ops = append(ops, op)
	}
	sort.Strings(ops)
	for _, op := range ops {
		for _, k := range []class{classNormal, classBurst, classRecovery} {
			l := s.Latency[op][string(k)]
			if l.N == 0 {
				continue
			}
			fmt.Fprintf(&b, "| %s | %s | %d | %d | %.0f | %.0f | %.0f | %.0f | %.0f |\n", op, k, l.N, l.Errors, l.P50, l.P95, l.P99, l.P999, l.Max)
		}
	}
	b.WriteString("\n## Non-2xx responses by operation, class and code\n\n")
	for _, op := range ops {
		for _, k := range []class{classNormal, classBurst, classRecovery} {
			var parts []string
			for code, n := range s.Codes[op][string(k)] {
				if code != "2xx" {
					parts = append(parts, fmt.Sprintf("%s x%d", code, n))
				}
			}
			sort.Strings(parts)
			if len(parts) > 0 {
				fmt.Fprintf(&b, "- %s / %s: %s\n", op, k, strings.Join(parts, ", "))
			}
		}
	}
	b.WriteString("\n## Resources (docker stats, 5 s samples, measured window)\n\n| container | n | CPU mean % | CPU p95 % | CPU max % | RSS start MiB | RSS max MiB | RSS end MiB |\n|---|---|---|---|---|---|---|---|\n")
	for _, r := range s.Resources {
		fmt.Fprintf(&b, "| %s | %d | %.0f | %.0f | %.0f | %.0f | %.0f | %.0f |\n", r.Container, r.N, r.CPUMean, r.CPUP95, r.CPUMax, r.RSSStart, r.RSSMax, r.RSSEnd)
	}
	b.WriteString("\n## Ledger\n\n")
	rep := s.Ledger
	fmt.Fprintf(&b, "- executions %d, targets %d, attempts %d, by status %v\n- core job runs: %v\n- claim delay after tick (fast hosts, seconds): %v\n- last claim after tick per tick (seconds): %v\n- unknown after start (seconds): %+v\n- top statements:\n",
		rep.Executions, rep.RequestedTargets, rep.Attempts, rep.ByStatus, rep.CoreJobs, rep.ClaimDelay, rep.QueueDrain, rep.UnknownLatency)
	for _, t := range rep.TopStatements {
		fmt.Fprintf(&b, "  - %.1f ms mean, %.0f ms max, %d calls, %.1f s total, %s: `%s`\n", t.MeanMS, t.MaxMS, t.Calls, t.TotalMS/1000, t.Class, strings.ReplaceAll(t.Query, "`", "'"))
	}
	fmt.Fprintf(&b, "- statements read: %d (top by total time); by class: %v\n- excluded from R5 by rule:\n", rep.StatementsRead, rep.StatementClasses)
	var srcs []string
	for k := range rep.StatementSources {
		srcs = append(srcs, k)
	}
	sort.Strings(srcs)
	for _, k := range srcs {
		t := rep.StatementSources[k]
		fmt.Fprintf(&b, "  - %s: %d statements, %d calls, %.1f s total, worst mean %.1f ms\n", k, t.N, t.Calls, t.TotalMS/1000, t.WorstMS)
	}
	for _, w := range rep.StatementWarnings {
		fmt.Fprintf(&b, "- WARNING %s\n", w)
	}
	fmt.Fprintf(&b, "- retention: old attempts at window start %d, end %d; retention DELETE rows %d (-1: not measured)\n", rep.Retention.OldStart, rep.Retention.OldEnd, rep.Retention.DeletedAttempts)
	if s.Audit != nil {
		b.WriteString(s.Audit.markdown())
	}
	if len(s.Events) > 0 {
		b.WriteString("\n## Chaos events\n\n")
		for _, e := range s.Events {
			fmt.Fprintf(&b, "- +%s %s %s: issued %s, returned %s %s\n", e.Offset, e.Action, e.Service, e.At.UTC().Format("15:04:05"), e.Done.UTC().Format("15:04:05"), e.Err)
		}
	}
	if len(s.Violations) > 0 {
		b.WriteString("\n## Client violations\n\n")
		for _, v := range s.Violations {
			fmt.Fprintf(&b, "- %s\n", v)
		}
	}
	return os.WriteFile(filepath.Join(c.out, "summary.md"), []byte(b.String()), 0o644)
}
