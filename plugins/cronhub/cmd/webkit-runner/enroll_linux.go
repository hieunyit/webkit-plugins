package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"net/http"
	"strings"
	"time"
)

type enrollmentRequest struct {
	PluginID string `json:"plugin_id"`
	RunnerID string `json:"runner_id"`
	CSR      string `json:"csr_pem"`
}

type enrollmentResponse struct {
	CertificatePEM string    `json:"certificate_pem"`
	Token          string    `json:"token"`
	ExpiresAt      time.Time `json:"expires_at"`
	Generation     int       `json:"generation"`
	ScopeID        string    `json:"scope_id"`
	Environment    string    `json:"env"`
}

func enroll(ctx context.Context, cfg config, state *stateStore, token string) error {
	if !validToken(token, "wken_") {
		return errors.New("invalid enrollment token")
	}
	roots, err := cfg.roots()
	if err != nil {
		return err
	}
	client := &apiClient{
		origin: strings.TrimSuffix(cfg.Server, "/"),
		runner: cfg.binding(),
		http:   newHTTPClient(roots, nil),
		token:  token,
	}
	defer client.http.CloseIdleConnections()
	_, err = exchangeCredentials(ctx, state, client, "/api/v1/auth/machine-enrollments", 0)
	return err
}

func exchangeCredentials(ctx context.Context, state *stateStore, client *apiClient, path string, previousGeneration int) (credentials, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return credentials{}, err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return credentials{}, err
	}
	csrDER, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{
		Subject: pkix.Name{CommonName: client.runner.RunnerID},
	}, key)
	if err != nil {
		return credentials{}, err
	}
	request := enrollmentRequest{
		PluginID: "cronhub",
		RunnerID: client.runner.RunnerID,
		CSR:      string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: csrDER})),
	}
	var response enrollmentResponse
	if _, err := client.post(ctx, path, request, &response, http.StatusOK); err != nil {
		return credentials{}, err
	}
	creds := credentials{
		CertificatePEM: response.CertificatePEM,
		KeyPEM:         string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})),
		Token:          response.Token,
		ExpiresAt:      response.ExpiresAt,
		Generation:     response.Generation,
		RunnerID:       client.runner.RunnerID,
		ScopeID:        response.ScopeID,
		Environment:    response.Environment,
	}
	if creds.Generation <= previousGeneration {
		return credentials{}, errors.New("server did not advance the machine credential generation")
	}
	if _, err := creds.validate(client.runner); err != nil {
		return credentials{}, err
	}
	if err := state.write(credentialFile, creds); err != nil {
		return credentials{}, err
	}
	return creds, nil
}
