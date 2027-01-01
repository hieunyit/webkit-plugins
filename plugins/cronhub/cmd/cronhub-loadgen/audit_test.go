package main

import (
	"strings"
	"testing"
	"time"
)

func TestSummarizeAudit(t *testing.T) {
	from := time.Unix(1000, 0)
	to := from.Add(10 * time.Second)
	at := func(s int, pending int64, waiters int64, wal int64) auditSample {
		return auditSample{At: from.Add(time.Duration(s) * time.Second), Pending: pending, HeadWaiters: waiters, WALBytes: wal}
	}
	w := summarizeAudit([]auditSample{at(-1, 99, 9, 1), at(0, 2, 0, 100), at(5, 10, 2, 400), at(9, 6, 0, 700), at(11, 3, 0, 800), at(13, 0, 0, 900)}, from, to)
	if w.Samples != 3 || w.PendingMax != 10 || w.PendingMean != 6 || w.PendingAtEnd != 6 || w.HeadWaitSamples != 1 || w.HeadWaitersMax != 2 || w.WALBytes != 600 {
		t.Fatalf("window = %+v", w)
	}
	if w.EmptyAfterEndS != 3 {
		t.Fatalf("first empty after end = %v", w.EmptyAfterEndS)
	}
	if e := summarizeAudit(nil, from, to); e.EmptyAfterEndS != -1 || e.Samples != 0 {
		t.Fatalf("empty = %+v", e)
	}
}

func TestAuditChecks(t *testing.T) {
	good := chainProof{Events: 10, Hashed: 10, CronHub: 4, CronHubHashed: 4, MaxSeq: 10, HeadSeq: 10}
	run := func(mode string, p *chainProof) *summary {
		s := &summary{}
		auditChecks(s, &auditReport{Mode: mode, Proof: p})
		return s
	}
	if s := run(tamperNone, &chainProof{Events: 10}); s.pass != 1 || s.fail != 0 {
		t.Fatalf("none, nothing hashed: %+v", s.Checks)
	}
	if s := run(tamperNone, &chainProof{Events: 10, Hashed: 1}); s.fail != 1 {
		t.Fatalf("none with a hashed event: %+v", s.Checks)
	}
	if s := run(tamperNone, nil); s.fail != 1 {
		t.Fatalf("none, unreadable proof: %+v", s.Checks)
	}
	if s := run(tamperHashChain, &good); s.pass != 2 || s.fail != 0 {
		t.Fatalf("good proof: %+v", s.Checks)
	}
	for name, mut := range map[string]func(*chainProof){
		"chain off":   func(p *chainProof) { p.Hashed, p.CronHubHashed, p.MaxSeq, p.HeadSeq = 0, 0, 0, 0 },
		"broken link": func(p *chainProof) { p.Breaks = 1 },
		"unhashed":    func(p *chainProof) { p.Hashed = 9 },
		"head behind": func(p *chainProof) { p.HeadSeq = 9 },
		"backlog":     func(p *chainProof) { p.Pending = 1 },
		"quarantine":  func(p *chainProof) { p.Quarantined = 1 },
	} {
		p := good
		mut(&p)
		if s := run(tamperHashChain, &p); s.fail == 0 {
			t.Errorf("%s: no failed check", name)
		}
	}
	if s := run(tamperHashChain, nil); s.fail != 2 {
		t.Fatalf("unreadable proof: %+v", s.Checks)
	}
}

func TestAuditStatementsAndHarnessClass(t *testing.T) {
	if c, _ := classifyStatement(auditSampleSQL); c != classHarness {
		t.Fatalf("sample statement classified %s", c)
	}
	got := auditStatements([]rawStatement{
		{Query: auditSampleSQL, TotalMS: 100},
		{Query: "-- name: LockChainHead :one\nSELECT last_seq, last_hash FROM core.audit_chain_head WHERE id = $1 FOR UPDATE", TotalMS: 1},
		{Query: "SELECT core_api.audit_append($1,$2)", TotalMS: 5},
		{Query: "UPDATE cronhub.runners SET last_seen_at=now()", TotalMS: 50},
	})
	if len(got) != 2 || !strings.Contains(got[0].Query, "audit_append") || !strings.Contains(got[1].Query, "audit_chain_head") {
		t.Fatalf("got %+v", got)
	}
}
