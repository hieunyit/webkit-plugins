package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// fakeIssuer answers /api/v1/auth/machine-renewals like Webkit: it checks the bearer, signs the CSR and raises the generation.
type fakeIssuer struct {
	t      *testing.T
	ca     *x509.Certificate
	caKey  *ecdsa.PrivateKey
	gen    int
	calls  int
	refuse bool
	mu     sync.Mutex
	// peers records the client certificate serial and CN presented on /ping
	peerCN string
}

func (f *fakeIssuer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/ping" { // a protocol request with the credential the runner holds now
		f.mu.Lock()
		f.peerCN = ""
		if len(r.TLS.PeerCertificates) == 1 {
			f.peerCN = r.TLS.PeerCertificates[0].Subject.CommonName
		}
		f.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer wkmt_new" || f.peerCN != "r-1" {
			http.Error(w, `{"code":"unauthenticated"}`, http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	f.mu.Lock()
	f.calls++
	f.mu.Unlock()
	if r.URL.Path != "/api/v1/auth/machine-renewals" || r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer wkmt_old" {
		http.Error(w, `{"code":"unauthenticated"}`, http.StatusUnauthorized)
		return
	}
	if f.refuse {
		http.Error(w, `{"code":"unauthenticated"}`, http.StatusUnauthorized)
		return
	}
	var in struct {
		PluginID string `json:"plugin_id"`
		RunnerID string `json:"runner_id"`
		CSR      string `json:"csr_pem"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.PluginID != "cronhub" || in.RunnerID != "r-1" {
		http.Error(w, `{"code":"bad_request"}`, http.StatusBadRequest)
		return
	}
	block, _ := pem.Decode([]byte(in.CSR))
	csr, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil {
		f.t.Error(err)
		return
	}
	f.gen++
	der, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{SerialNumber: big.NewInt(int64(f.gen) + 100), Subject: pkix.Name{CommonName: in.RunnerID},
		NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(24 * time.Hour), ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}, f.ca, csr.PublicKey, f.caKey)
	if err != nil {
		f.t.Error(err)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"certificate_pem": string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		"token": "wkmt_new", "expires_at": time.Now().Add(24 * time.Hour), "generation": f.gen, "scope_id": "s", "env": "e"})
}

func newRenewFixture(t *testing.T) (*fakeRunner, *fakeIssuer, *httptest.Server) {
	caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "t"}, IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageCertSign, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(48 * time.Hour)}
	if der, err := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey); err != nil {
		t.Fatal(err)
	} else if ca, err = x509.ParseCertificate(der); err != nil {
		t.Fatal(err)
	}
	iss := &fakeIssuer{t: t, ca: ca, caKey: caKey, gen: 4}
	srv := httptest.NewUnstartedServer(iss)
	srv.TLS = &tls.Config{ClientAuth: tls.RequestClientCert}
	srv.StartTLS()
	caFile := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(caFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0o644); err != nil {
		t.Fatal(err)
	}
	w := &world{rec: newRecorder(), endpoints: []string{srv.URL}, caFile: caFile, renewBefore: renewBefore}
	r := newFake(w, 3, profFast, "r-1", "s", "e", "")
	r.client = srv.Client()
	r.bearer = "wkmt_old"
	r.generation = 4
	return r, iss, srv
}

// A runner schedules its renewal 11 h before the 24 h expiry, so the first renewal falls 13 h after enrollment.
func TestRenewalDueElevenHoursBeforeExpiry(t *testing.T) {
	r, _, srv := newRenewFixture(t)
	defer srv.Close()
	enrolled := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	r.credExpires = enrolled.Add(24 * time.Hour)
	r.scheduleRenewal(enrolled)
	if want := enrolled.Add(13 * time.Hour); !r.nextRenew.Equal(want) {
		t.Fatalf("first renewal due %s, want %s", r.nextRenew, want)
	}
}

func TestRenewCredentialSwapsCredentialAndSchedulesNext(t *testing.T) {
	r, iss, srv := newRenewFixture(t)
	defer srv.Close()
	r.credExpires = time.Now().Add(10 * time.Hour)
	r.renewCredential(context.Background())
	if r.bearer != "wkmt_new" || r.generation != 5 || iss.calls != 1 || r.w.credRenewed.Load() != 1 || r.w.credRenewFailed.Load() != 0 {
		t.Fatalf("bearer %q generation %d calls %d renewed %d failed %d", r.bearer, r.generation, iss.calls, r.w.credRenewed.Load(), r.w.credRenewFailed.Load())
	}
	if c, _ := r.creds(); len(c.Transport.(*http.Transport).TLSClientConfig.Certificates) != 1 {
		t.Fatal("the new client has no client certificate")
	}
	// The renewed credential is accepted: a protocol request with the new client and token carries the new certificate (CN = runner id).
	if st, cerr := r.post(context.Background(), "heartbeat", "/ping", map[string]string{}, nil, http.StatusNoContent); cerr != nil || st != http.StatusNoContent {
		t.Fatalf("request with the renewed credential: status %d err %v", st, cerr)
	}
	if iss.peerCN != "r-1" {
		t.Fatalf("server saw client certificate CN %q, want r-1", iss.peerCN)
	}
	if d := time.Until(r.nextRenew); d < 12*time.Hour || d > 13*time.Hour+time.Minute {
		t.Fatalf("next renewal in %s, want about 13 h", d)
	}
	if len(r.w.renewLog) != 1 || !r.w.renewLog[0].Success || r.w.renewLog[0].RunnerIdx != 3 {
		t.Fatalf("renewal log %+v", r.w.renewLog)
	}
}

// A refused renewal keeps the old credential and retries with a growing cooldown capped at 15 minutes.
func TestRenewCredentialRefusalKeepsCredentialAndBacksOff(t *testing.T) {
	r, iss, srv := newRenewFixture(t)
	defer srv.Close()
	iss.refuse = true
	r.credExpires = time.Now().Add(10 * time.Hour)
	var last time.Duration
	for i := 1; i <= 8; i++ {
		r.renewCredential(context.Background())
		d := time.Until(r.nextRenew)
		if i == 1 && (d > renewCooldownBase || d < renewCooldownBase-5*time.Second) {
			t.Fatalf("first cooldown %s", d)
		}
		if d < last-5*time.Second || d > renewCooldownMax {
			t.Fatalf("cooldown %s after %s on attempt %d", d, last, i)
		}
		last = d
	}
	if r.bearer != "wkmt_old" || r.generation != 4 || r.w.credRenewFailed.Load() != 8 || r.w.credRenewed.Load() != 0 {
		t.Fatalf("bearer %q generation %d failed %d", r.bearer, r.generation, r.w.credRenewFailed.Load())
	}
	if last < renewCooldownMax-5*time.Second {
		t.Fatalf("cooldown did not reach the cap: %s", last)
	}
}

func TestRenewTestAfterRenewsOnce(t *testing.T) {
	r, _, srv := newRenewFixture(t)
	defer srv.Close()
	r.w.renewTestAfter = 5 * time.Minute
	now := time.Now()
	r.credExpires = now.Add(24 * time.Hour)
	r.scheduleRenewal(now)
	if !r.nextRenew.Equal(now.Add(5 * time.Minute)) {
		t.Fatalf("test renewal due %s", r.nextRenew)
	}
	r.renewCredential(context.Background())
	if !r.nextRenew.IsZero() {
		t.Fatalf("a second renewal is scheduled: %s", r.nextRenew)
	}
}

// The prober posts as another runner from its own goroutine while that runner renews; the client and token must be read
// and swapped as one pair (run with -race: an unguarded r.client/r.bearer pair is reported here).
func TestRenewalWhileAnotherGoroutinePostsIsRaceFree(t *testing.T) {
	r, _, srv := newRenewFixture(t)
	defer srv.Close()
	r.credExpires = time.Now().Add(10 * time.Hour)
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
			}
			r.post(context.Background(), "probe", "/ping", map[string]string{}, nil, http.StatusNoContent)
		}
	}()
	for i := 0; i < 3; i++ {
		r.renewCredential(context.Background())
	}
	close(stop)
	<-done
}
