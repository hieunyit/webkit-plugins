package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/tls"
	"crypto/x509"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
)

// adminSession is a minimal Webkit API session (cookie jar and CSRF token), the way the E2E fixtures drive the
// platform: invitation, password, MFA enrollment, step-up with a recovery code. It is only used for setup, the
// operator traffic and the final job pause; the machine traffic never uses it.
type adminSession struct {
	base string
	http *http.Client
	csrf string
	// recovery holds unused recovery codes; each step-up consumes one so TOTP steps stay free.
	recovery []string
	email    string
	userID   string
}

func tlsClient(caFile string, timeout time.Duration, certs ...tls.Certificate) (*http.Client, error) {
	var roots *x509.CertPool
	if caFile != "" {
		pem, err := os.ReadFile(caFile)
		if err != nil {
			return nil, err
		}
		roots = x509.NewCertPool()
		if !roots.AppendCertsFromPEM(pem) {
			return nil, errors.New("invalid CA file")
		}
	}
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: roots, Certificates: certs},
			MaxIdleConnsPerHost: 4,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, nil
}

func newAdminSession(base, caFile string) (*adminSession, error) {
	c, err := tlsClient(caFile, 60*time.Second)
	if err != nil {
		return nil, err
	}
	jar, _ := cookiejar.New(nil)
	c.Jar = jar
	return &adminSession{base: strings.TrimSuffix(base, "/"), http: c}, nil
}

type apiResult struct {
	Status int
	Body   []byte
}

func (r apiResult) decode(v any) error { return json.Unmarshal(r.Body, v) }

func (s *adminSession) do(ctx context.Context, method, path string, body any, headers map[string]string) (apiResult, error) {
	var rd io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return apiResult{}, err
		}
		rd = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.base+"/api/v1"+path, rd)
	if err != nil {
		return apiResult{}, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Origin", s.base)
	if s.csrf != "" {
		req.Header.Set("CSRF-Token", s.csrf)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := s.http.Do(req)
	if err != nil {
		return apiResult{}, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	var token struct {
		CSRF string `json:"csrf_token"`
	}
	if json.Unmarshal(data, &token) == nil && token.CSRF != "" {
		s.csrf = token.CSRF
	}
	return apiResult{Status: resp.StatusCode, Body: data}, nil
}

// okRetry is ok for the setup and teardown phases, which run while the fleet is already polling: the plugin answers
// 503 plugin_unavailable (reason concurrency) when its request slots are taken, and the request is sent again with the
// same Idempotency-Key, so a request that did commit is replayed, not repeated. The measured traffic never retries.
func (s *adminSession) okRetry(ctx context.Context, method, path string, body any, headers map[string]string) (apiResult, error) {
	h := map[string]string{}
	if method == http.MethodPost && !strings.HasPrefix(path, "/auth") {
		h["Idempotency-Key"] = uuid.NewString()
	}
	for k, v := range headers {
		h[k] = v
	}
	var res apiResult
	var err error
	for attempt := 1; attempt <= 1; attempt++ { // lab: no retries, a 5xx is a finding
		res, err = s.ok(ctx, method, path, body, h)
		if err == nil || res.Status != http.StatusServiceUnavailable {
			return res, err
		}
		select {
		case <-ctx.Done():
			return res, ctx.Err()
		case <-time.After(time.Duration(attempt) * 2 * time.Second):
		}
	}
	return res, err
}

// ok sends the request (POSTs outside /auth carry an Idempotency-Key) and fails on any status >= 300.
func (s *adminSession) ok(ctx context.Context, method, path string, body any, headers map[string]string) (apiResult, error) {
	h := map[string]string{}
	if method == http.MethodPost && !strings.HasPrefix(path, "/auth") {
		h["Idempotency-Key"] = uuid.NewString()
	}
	for k, v := range headers {
		h[k] = v
	}
	res, err := s.do(ctx, method, path, body, h)
	if f := os.Getenv("MIX_OPLOG"); f != "" {
		if fh, e := os.OpenFile(f, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); e == nil {
			fmt.Fprintf(fh, "%s %s %s %s -> %d\n", time.Now().UTC().Format("15:04:05"), s.base[strings.LastIndex(s.base, ":")+1:], method, path, res.Status)
			fh.Close()
		}
	}
	if err != nil {
		return res, err
	}
	if res.Status >= 300 {
		return res, fmt.Errorf("%s %s -> %d %s", method, path, res.Status, truncate(string(res.Body), 300))
	}
	return res, nil
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "..."
	}
	return s
}

func totpNow(secretB32 string, at time.Time) (string, error) {
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(strings.TrimRight(secretB32, "=")))
	if err != nil {
		return "", err
	}
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(at.Unix()/30))
	mac := hmac.New(sha1.New, key)
	mac.Write(counter[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0xf
	n := (uint32(sum[off]&0x7f) << 24) | uint32(sum[off+1])<<16 | uint32(sum[off+2])<<8 | uint32(sum[off+3])
	return fmt.Sprintf("%06d", n%1000000), nil
}

// accept consumes a one-use invitation (printed by `webkit create-admin`) and enrolls MFA.
func (s *adminSession) accept(ctx context.Context, invite, password, name string) error {
	token := invite[strings.LastIndex(invite, "/")+1:]
	if _, err := s.ok(ctx, "POST", "/auth/invitation-acceptances", map[string]string{"token": token, "password": password, "name": name}, nil); err != nil {
		return err
	}
	res, err := s.ok(ctx, "POST", "/auth/sessions/current:enrollMfa", map[string]any{}, nil)
	if err != nil {
		return err
	}
	var mfa struct {
		Secret string `json:"secret"`
	}
	if err := res.decode(&mfa); err != nil {
		return err
	}
	code, err := totpNow(mfa.Secret, time.Now())
	if err != nil {
		return err
	}
	res, err = s.ok(ctx, "POST", "/auth/sessions/current:confirmMfa", map[string]string{"code": code}, nil)
	if err != nil {
		return err
	}
	var done struct {
		Recovery []string `json:"recovery_codes"`
	}
	if err := res.decode(&done); err != nil {
		return err
	}
	s.recovery = done.Recovery
	res, err = s.ok(ctx, "GET", "/me", nil, nil)
	if err != nil {
		return err
	}
	var me struct {
		ID    string `json:"id"`
		Email string `json:"email"`
	}
	if err := res.decode(&me); err != nil {
		return err
	}
	s.userID, s.email = me.ID, me.Email
	return nil
}

// elevate performs the step-up the sensitive writes need (valid for 15 minutes) with one recovery code.
func (s *adminSession) elevate(ctx context.Context) error {
	if len(s.recovery) == 0 {
		return errors.New("no recovery code left for step-up")
	}
	code := s.recovery[0]
	s.recovery = s.recovery[1:]
	_, err := s.ok(ctx, "POST", "/auth/sessions/current:reauthenticate", map[string]string{"recovery_code": code}, nil)
	return err
}
