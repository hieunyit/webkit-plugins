package backend

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/observations"
	"github.com/jackc/pgx/v5"
)

type errorResponse struct {
	Error string `json:"error"`
}

type observationEntryResponse struct {
	Source   string `json:"source"`
	Ref      string `json:"ref"`
	Calendar string `json:"calendar"`
	TZ       string `json:"tz"`
}

type observationsResponse struct {
	ScopeID  string                     `json:"scope_id"`
	RunnerID string                     `json:"runner_id"`
	Version  uint64                     `json:"version"`
	Entries  []observationEntryResponse `json:"entries"`
}

func (p *Plugin) handleGetObservations(w http.ResponseWriter, r *http.Request) {
	if p.deps.Authz == nil {
		writeJSONError(w, http.StatusForbidden, "forbidden")
		return
	}
	if err := checkObservationRead(r.Context(), p.deps.Authz, r.URL.Query().Get("scope_id")); err != nil {
		writeJSONError(w, http.StatusForbidden, "forbidden")
		return
	}

	query := r.URL.Query()
	scopeID, ok := parseCanonicalUUID(query.Get("scope_id"))
	if !ok {
		writeJSONError(w, http.StatusBadRequest, "invalid scope_id")
		return
	}
	runnerID, ok := parseCanonicalUUID(query.Get("runner_id"))
	if !ok {
		writeJSONError(w, http.StatusBadRequest, "invalid runner_id")
		return
	}

	if p.deps.Tx == nil {
		writeJSONError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	var snap *observations.Snapshot
	err := p.deps.Tx.WithTx(r.Context(), func(tx pgx.Tx) error {
		var loadErr error
		snap, loadErr = observations.NewStore().Load(r.Context(), tx, scopeID, runnerID)
		return loadErr
	})
	if err != nil {
		if errors.Is(err, observations.ErrInvalidScope) {
			writeJSONError(w, http.StatusBadRequest, "invalid scope")
			return
		}
		writeJSONError(w, http.StatusInternalServerError, "failed to load observations")
		return
	}

	resp := observationsResponse{
		ScopeID:  scopeID,
		RunnerID: runnerID,
		Entries:  make([]observationEntryResponse, 0),
	}
	if snap != nil {
		resp.ScopeID = snap.ScopeID
		resp.RunnerID = snap.RunnerID
		resp.Version = snap.Version
		resp.Entries = make([]observationEntryResponse, 0, len(snap.Entries))
		for _, entry := range snap.Entries {
			resp.Entries = append(resp.Entries, observationEntryResponse{
				Source:   string(entry.Source),
				Ref:      entry.Ref,
				Calendar: entry.Calendar,
				TZ:       entry.TZ,
			})
		}
	}

	writeJSON(w, http.StatusOK, resp)
}

func parseCanonicalUUID(raw string) (string, bool) {
	if raw == "" {
		return "", false
	}
	parsed, err := uuid.Parse(raw)
	if err != nil {
		return "", false
	}
	canonical := parsed.String()
	if canonical != raw {
		return "", false
	}
	return canonical, true
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, errorResponse{Error: msg})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
