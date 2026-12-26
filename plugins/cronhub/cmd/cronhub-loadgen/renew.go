package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Machine credential renewal, as cmd/webkit-runner does it (runner_linux.go, enroll_linux.go): a credential lives 24 h,
// the server accepts a renewal only while it expires within 12 h, and the runner starts renewing renewBefore (11 h) before
// expiry. The request is POST /api/v1/auth/machine-renewals with the current client certificate and bearer token, a new
// P-256 key and CSR; the answer carries a new certificate, token and a higher generation. A failed renewal is retried with
// a cooldown of 1 minute doubling to 15 minutes while the old credential is valid.
const (
	renewBefore       = 11 * time.Hour
	renewCooldownBase = time.Minute
	renewCooldownMax  = 15 * time.Minute
)

// renewalEvent is one renewal attempt, written to renewals.csv.
type renewalEvent struct {
	At         time.Time
	RunnerIdx  int
	Success    bool
	Status     int
	Code       string
	MS         float64
	Generation int
}

// scheduleRenewal sets when the next renewal is due (now is the enrollment or renewal instant).
func (r *fakeRunner) scheduleRenewal(now time.Time) {
	switch {
	case r.w.renewTestAfter > 0 && r.renewed == 0:
		r.nextRenew = now.Add(r.w.renewTestAfter) // test aid: once, shortly after enrollment
	case r.w.renewTestAfter > 0:
		r.nextRenew = time.Time{}
	case r.credExpires.IsZero():
		r.nextRenew = time.Time{}
	default:
		r.nextRenew = r.credExpires.Add(-r.w.renewBefore)
	}
}

func (r *fakeRunner) renewCooldown() time.Duration {
	d := renewCooldownMax
	if r.renewFailures-1 < 10 && renewCooldownBase<<(r.renewFailures-1) < renewCooldownMax {
		d = renewCooldownBase << (r.renewFailures - 1)
	}
	return d
}

func (w *world) logRenewal(e renewalEvent) {
	w.renewMu.Lock()
	w.renewLog = append(w.renewLog, e)
	w.renewMu.Unlock()
}

// renewCredential exchanges the current credential for a new one. It runs between two cycles of the runner's own
// goroutine; the prober goroutine may post as this runner at any time, so the client and token are swapped as one pair
// under credMu (creds, setCreds).
func (r *fakeRunner) renewCredential(ctx context.Context) {
	started := time.Now()
	ev := renewalEvent{At: started, RunnerIdx: r.idx}
	fail := func(status int, code string) {
		r.renewFailures++
		r.nextRenew = time.Now().Add(r.renewCooldown())
		r.w.credRenewFailed.Add(1)
		ev.Status, ev.Code, ev.MS = status, code, float64(time.Since(started).Microseconds())/1000
		r.w.logRenewal(ev)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		fail(0, "key")
		return
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		fail(0, "key")
		return
	}
	csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: r.id}}, key)
	if err != nil {
		fail(0, "csr")
		return
	}
	var resp struct {
		CertificatePEM string    `json:"certificate_pem"`
		Token          string    `json:"token"`
		ExpiresAt      time.Time `json:"expires_at"`
		Generation     int       `json:"generation"`
		ScopeID        string    `json:"scope_id"`
		Env            string    `json:"env"`
	}
	req := map[string]string{"plugin_id": "cronhub", "runner_id": r.id,
		"csr_pem": string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: csr}))}
	cur, bearer := r.creds()
	status, cerr := r.postWith(ctx, cur, "credential_renew", "/api/v1/auth/machine-renewals", bearer, req, &resp, http.StatusOK)
	if cerr != nil {
		if ctx.Err() == nil {
			fail(status, cerr.code)
		}
		return
	}
	if resp.ScopeID != r.scope || resp.Env != r.env || resp.Generation <= r.generation || !resp.ExpiresAt.After(time.Now()) {
		fail(status, "bad_answer")
		return
	}
	cert, err := tls.X509KeyPair([]byte(resp.CertificatePEM), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}))
	if err != nil {
		fail(status, "bad_certificate")
		return
	}
	c, err := tlsClient(r.w.caFile, requestTimeout, cert)
	if err != nil {
		fail(status, "client")
		return
	}
	tr := c.Transport.(*http.Transport)
	tr.MaxIdleConnsPerHost = 1
	tr.IdleConnTimeout = 30 * time.Second
	r.setCreds(c, resp.Token).CloseIdleConnections()
	r.credExpires, r.generation, r.renewFailures = resp.ExpiresAt, resp.Generation, 0
	r.renewed++
	r.scheduleRenewal(time.Now())
	r.w.credRenewed.Add(1)
	ev.Success, ev.Status, ev.Generation, ev.MS = true, status, resp.Generation, float64(time.Since(started).Microseconds())/1000
	r.w.logRenewal(ev)
}

// writeRenewals writes one line per renewal attempt (no tokens, no certificates).
func writeRenewals(dir string, w *world) error {
	w.renewMu.Lock()
	evs := append([]renewalEvent(nil), w.renewLog...)
	w.renewMu.Unlock()
	if len(evs) == 0 {
		return nil
	}
	sort.Slice(evs, func(i, j int) bool { return evs[i].At.Before(evs[j].At) })
	var b strings.Builder
	b.WriteString("at_utc,runner_idx,success,status,code,ms,generation\n")
	for _, e := range evs {
		fmt.Fprintf(&b, "%s,%d,%t,%d,%s,%.1f,%d\n", e.At.UTC().Format("2006-01-02T15:04:05.000Z"), e.RunnerIdx, e.Success, e.Status, e.Code, e.MS, e.Generation)
	}
	return os.WriteFile(filepath.Join(dir, "renewals.csv"), []byte(b.String()), 0o644)
}
