package main

// Cost of Webkit's audit hash chain (audit.tamper_evidence). A plugin's entries are queued in
// core.audit_plugin_pending inside its transaction and chained later by the core's drain; with hash_chain the core's own
// entries and each drain batch take the row lock of core.audit_chain_head. This file samples the queue, the lock waits and
// the WAL position every second, and proves at the end of a run whether the chain was really written. Nothing here is an
// acceptance gate; the harness checks A0 (none) and A1, A2 (hash_chain) of thresholds.md section 9 make sure the run
// measured what it claims to measure, and fail it otherwise.

import (
	"context"
	"encoding/csv"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	tamperNone      = "none"
	tamperHashChain = "hash_chain"
)

// auditSampleSQL is one sample. The leading comment marks it as harness in pg_stat_statements (statements.go).
const auditSampleSQL = `SELECT /* loadgen-audit */
 (SELECT count(*) FROM core.audit_plugin_pending),
 (SELECT coalesce(extract(epoch FROM clock_timestamp()-min(queued_at)),0)::float8 FROM core.audit_plugin_pending),
 (SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock'),
 (SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock' AND query ILIKE '%audit_chain_head%' AND pid<>pg_backend_pid()),
 (SELECT coalesce(max(extract(epoch FROM clock_timestamp()-query_start))*1000,0)::float8 FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock' AND query ILIKE '%audit_chain_head%' AND pid<>pg_backend_pid()),
 (SELECT count(*) FROM core.audit_plugin_quarantine),
 pg_wal_lsn_diff(pg_current_wal_lsn(),'0/0')::int8`

type auditSample struct {
	At          time.Time
	Pending     int64
	OldestS     float64 // age of the oldest queued entry
	LockWaiters int64   // backends waiting on any lock
	HeadWaiters int64   // of those, in a statement naming the chain head (a wait inside a plpgsql function is not seen)
	HeadWaitMS  float64 // longest running time of such a statement
	Quarantined int64
	WALBytes    int64 // WAL position since the cluster start
}

type auditMonitor struct {
	mu      sync.Mutex
	samples []auditSample
	errors  int
}

func (m *auditMonitor) run(ctx context.Context, db *pgxpool.Pool, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		x := auditSample{At: time.Now()}
		err := db.QueryRow(ctx, auditSampleSQL).Scan(&x.Pending, &x.OldestS, &x.LockWaiters, &x.HeadWaiters, &x.HeadWaitMS, &x.Quarantined, &x.WALBytes)
		m.mu.Lock()
		if err == nil {
			m.samples = append(m.samples, x)
		} else if ctx.Err() == nil {
			m.errors++
		}
		m.mu.Unlock()
	}
}

func (m *auditMonitor) snapshot() ([]auditSample, int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]auditSample(nil), m.samples...), m.errors
}

func (m *auditMonitor) writeCSV(path string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	_ = w.Write([]string{"time", "pending", "oldest_pending_s", "lock_waiters", "chain_head_waiters", "chain_head_wait_ms", "quarantined", "wal_bytes"})
	samples, _ := m.snapshot()
	for _, x := range samples {
		_ = w.Write([]string{x.At.UTC().Format("2006-01-02T15:04:05.000Z"), strconv.FormatInt(x.Pending, 10), fmt.Sprintf("%.3f", x.OldestS),
			strconv.FormatInt(x.LockWaiters, 10), strconv.FormatInt(x.HeadWaiters, 10), fmt.Sprintf("%.1f", x.HeadWaitMS),
			strconv.FormatInt(x.Quarantined, 10), strconv.FormatInt(x.WALBytes, 10)})
	}
	w.Flush()
	return w.Error()
}

// auditWindow summarizes the samples of the measured window.
type auditWindow struct {
	Samples         int     `json:"samples"`
	PendingMean     float64 `json:"pending_mean"`
	PendingP99      float64 `json:"pending_p99"`
	PendingMax      int64   `json:"pending_max"`
	PendingAtEnd    int64   `json:"pending_at_window_end"`
	OldestMaxS      float64 `json:"oldest_pending_age_max_s"`
	EmptyAfterEndS  float64 `json:"first_empty_sample_after_window_end_s"` // -1: never seen empty
	LockWaitersMax  int64   `json:"lock_waiters_max"`
	HeadWaitSamples int     `json:"samples_with_chain_head_waiters"`
	HeadWaitersMax  int64   `json:"chain_head_waiters_max"`
	HeadWaitMaxMS   float64 `json:"chain_head_wait_max_ms"`
	WALBytes        int64   `json:"wal_bytes"`
}

func summarizeAudit(samples []auditSample, from, to time.Time) auditWindow {
	w := auditWindow{EmptyAfterEndS: -1}
	var pend []float64
	var sum float64
	var walFirst, walLast int64
	for _, x := range samples {
		if !x.At.Before(to) {
			if w.EmptyAfterEndS < 0 && x.Pending == 0 {
				w.EmptyAfterEndS = x.At.Sub(to).Seconds()
			}
			continue
		}
		if x.At.Before(from) {
			continue
		}
		if len(pend) == 0 {
			walFirst = x.WALBytes
		}
		walLast = x.WALBytes
		pend = append(pend, float64(x.Pending))
		sum += float64(x.Pending)
		w.PendingAtEnd = x.Pending
		w.PendingMax = max(w.PendingMax, x.Pending)
		w.OldestMaxS = max(w.OldestMaxS, x.OldestS)
		w.LockWaitersMax = max(w.LockWaitersMax, x.LockWaiters)
		w.HeadWaitersMax = max(w.HeadWaitersMax, x.HeadWaiters)
		w.HeadWaitMaxMS = max(w.HeadWaitMaxMS, x.HeadWaitMS)
		if x.HeadWaiters > 0 {
			w.HeadWaitSamples++
		}
	}
	w.Samples = len(pend)
	if w.Samples > 0 {
		sort.Float64s(pend)
		w.PendingMean, w.PendingP99 = sum/float64(w.Samples), quantile(pend, .99)
		w.WALBytes = walLast - walFirst
	}
	return w
}

// auditStatements picks, from a pg_stat_statements read, the statements that write or chain audit entries. Their
// execution time includes the wait for the chain head lock.
func auditStatements(raw []rawStatement) []rawStatement {
	var out []rawStatement
	for _, r := range mergeByText(raw) {
		q := strings.Join(strings.Fields(r.Query), " ")
		if class, _ := classifyStatement(q); class == classHarness {
			continue
		}
		for _, s := range []string{"audit_chain_head", "audit_plugin_pending", "core.audit_events", "core.audit_pii", "core_api.audit_append"} {
			if strings.Contains(q, s) {
				if len(q) > 200 {
					q = q[:200]
				}
				r.Query = q
				out = append(out, r)
				break
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].TotalMS > out[j].TotalMS })
	return out
}

// chainProof is read from the database after the queue has been waited for.
type chainProof struct {
	Events        int64 `json:"audit_events"`
	Hashed        int64 `json:"audit_events_with_event_hash"`
	CronHub       int64 `json:"cronhub_events"`
	CronHubHashed int64 `json:"cronhub_events_with_event_hash"`
	MaxSeq        int64 `json:"max_hashed_seq"`
	HeadSeq       int64 `json:"chain_head_last_seq"`
	Breaks        int64 `json:"broken_links"` // prev_hash or seq does not follow the row before (MACs are not recomputed)
	Pending       int64 `json:"pending_at_end"`
	Quarantined   int64 `json:"quarantined"`
	MaxPendingCfg int64 `json:"audit_max_pending"`
}

func readChainProof(ctx context.Context, db *pgxpool.Pool) (chainProof, error) {
	var p chainProof
	err := db.QueryRow(ctx, `SELECT /* loadgen-audit */ count(*), count(event_hash), count(*) FILTER (WHERE module='cronhub'),
 count(event_hash) FILTER (WHERE module='cronhub'), coalesce(max(seq) FILTER (WHERE event_hash IS NOT NULL),0),
 (SELECT last_seq FROM core.audit_chain_head WHERE id=1),
 (SELECT count(*) FROM core.audit_plugin_pending), (SELECT count(*) FROM core.audit_plugin_quarantine),
 coalesce((SELECT max(audit_max_pending) FROM core.plugin_grants WHERE plugin_id='cronhub'),0)
 FROM core.audit_events`).Scan(&p.Events, &p.Hashed, &p.CronHub, &p.CronHubHashed, &p.MaxSeq, &p.HeadSeq, &p.Pending, &p.Quarantined, &p.MaxPendingCfg)
	if err != nil {
		return p, err
	}
	err = db.QueryRow(ctx, `SELECT /* loadgen-audit */ count(*) FROM (SELECT seq, prev_hash, lag(seq) OVER w AS last_seq, lag(event_hash) OVER w AS last_hash
 FROM core.audit_events WHERE event_hash IS NOT NULL WINDOW w AS (ORDER BY seq)) x
 WHERE last_seq IS NOT NULL AND (prev_hash IS DISTINCT FROM last_hash OR seq <> last_seq+1)`).Scan(&p.Breaks)
	return p, err
}

// auditReport is the audit part of the result files.
type auditReport struct {
	Mode          string         `json:"tamper_evidence"`
	HostCPUs      int            `json:"host_cpus"`
	Limits        string         `json:"container_cpu_limits"`
	LoadgenCPUPct float64        `json:"loadgen_cpu_pct_of_one_core"` // this process only, measured window
	Window        auditWindow    `json:"window"`
	Proof         *chainProof    `json:"proof"` // nil: could not be read
	Statements    []rawStatement `json:"statements"`
	// Log lines over the whole run: writes refused at audit_max_pending (PostgreSQL), drains that failed or ran out of
	// their 3 s (Webkit). -1: the log could not be read.
	RefusedWrites int `json:"refused_writes_log_lines"`
	DrainWarnings int `json:"drain_not_chained_log_lines"`
	SampleErrors  int `json:"sample_errors"`
}

// auditChecks adds A1 and A2 to a hash_chain run, and A0 to a run with none: that the run it is compared with wrote no
// chain (the flag only records what the stack was meant to run with).
func auditChecks(s *summary, a *auditReport) {
	if a.Mode != tamperHashChain {
		const a0 = "audit hash chain was off (no event hashed)"
		if p := a.Proof; p == nil {
			add(s, "A0", a0, "0 hashed", "the proof could not be read", yes(false))
		} else {
			add(s, "A0", a0, "0 hashed", fmt.Sprintf("events=%d hashed=%d", p.Events, p.Hashed), yes(p.Hashed == 0))
		}
		return
	}
	const a1, a2 = "audit hash chain was written (every event hashed and linked, head at the last one)", "audit backlog drained and nothing quarantined"
	p := a.Proof
	if p == nil {
		add(s, "A1", a1, "all hashed, 0 broken links", "the proof could not be read", yes(false))
		add(s, "A2", a2, "0 / 0", "the proof could not be read", yes(false))
		return
	}
	add(s, "A1", a1, "all hashed, 0 broken links",
		fmt.Sprintf("events=%d hashed=%d cronhub=%d cronhub-hashed=%d head=%d max-seq=%d broken=%d", p.Events, p.Hashed, p.CronHub, p.CronHubHashed, p.HeadSeq, p.MaxSeq, p.Breaks),
		yes(p.CronHubHashed > 0 && p.Hashed == p.Events && p.CronHubHashed == p.CronHub && p.Breaks == 0 && p.HeadSeq == p.MaxSeq))
	add(s, "A2", a2, "0 / 0", fmt.Sprintf("pending=%d quarantined=%d", p.Pending, p.Quarantined), yes(p.Pending == 0 && p.Quarantined == 0))
}

func (a *auditReport) markdown() string {
	var b strings.Builder
	w := a.Window
	fmt.Fprintf(&b, "\n## Audit chain\n\n- audit.tamper_evidence: %s\n- host CPUs %d, container CPU limits: %s; loadgen process %.0f %% of one core (measured window)\n", a.Mode, a.HostCPUs, a.Limits, a.LoadgenCPUPct)
	fmt.Fprintf(&b, "- queue (core.audit_plugin_pending, %d samples of 1 s): mean %.1f, p99 %.0f, max %d, at window end %d, oldest entry max %.3f s; first empty sample %.1f s after the window end (-1: never)\n",
		w.Samples, w.PendingMean, w.PendingP99, w.PendingMax, w.PendingAtEnd, w.OldestMaxS, w.EmptyAfterEndS)
	fmt.Fprintf(&b, "- lock waits (sampled): max backends waiting on any lock %d; on core.audit_chain_head: %d samples, max %d backends, longest %.0f ms\n", w.LockWaitersMax, w.HeadWaitSamples, w.HeadWaitersMax, w.HeadWaitMaxMS)
	fmt.Fprintf(&b, "- WAL written in the window: %.1f MiB\n", float64(w.WALBytes)/(1<<20))
	fmt.Fprintf(&b, "- log lines, whole run: writes refused at audit_max_pending %d, drains not finished %d; sample errors %d\n", a.RefusedWrites, a.DrainWarnings, a.SampleErrors)
	if p := a.Proof; p != nil {
		fmt.Fprintf(&b, "- proof: events %d, with event_hash %d; cronhub %d, with event_hash %d; chain head seq %d, max hashed seq %d, broken links %d; pending %d, quarantined %d, audit_max_pending %d\n",
			p.Events, p.Hashed, p.CronHub, p.CronHubHashed, p.HeadSeq, p.MaxSeq, p.Breaks, p.Pending, p.Quarantined, p.MaxPendingCfg)
	}
	b.WriteString("- audit statements in the window (pg_stat_statements; time includes lock waits):\n")
	for _, s := range a.Statements {
		fmt.Fprintf(&b, "  - %.2f ms mean, %.0f ms max, %d calls, %.1f s total: `%s`\n", s.MeanMS, s.MaxMS, s.Calls, s.TotalMS/1000, strings.ReplaceAll(s.Query, "`", "'"))
	}
	return b.String()
}

// waitAuditEmpty waits until no plugin audit entry is queued (it returns at once when the drain keeps up).
func waitAuditEmpty(ctx context.Context, db *pgxpool.Pool, limit time.Duration) {
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		n, err := one[int64](ctx, db, `SELECT /* loadgen-audit */ count(*) FROM core.audit_plugin_pending`)
		if (err == nil && n == 0) || !sleepCtx(ctx, time.Second) {
			return
		}
	}
}

// selfCPU is the user + system CPU time of this process.
func selfCPU() time.Duration {
	var u syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &u) != nil {
		return 0
	}
	return time.Duration(u.Utime.Nano() + u.Stime.Nano())
}
