package backend

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/observations"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
	"github.com/jackc/pgx/v5"
)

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
	query := r.URL.Query()
	// Authorize before validating so a caller without access learns nothing about the inputs. A non-canonical
	// scope_id is checked as a system-wide permission. A denial is 403, an Authz infrastructure failure or a
	// missing Authz dependency is 503 (Plugin.authorize), never disguised as forbidden.
	if err := p.authorizeObservations(r.Context(), query.Get("scope_id")); err != nil {
		controlError(w, r, err)
		return
	}

	scopeID, ok := parseCanonicalUUID(query.Get("scope_id"))
	if !ok {
		controlError(w, r, invalidParam("scope_id", apierr.FieldInvalidFormat, "scope_id must be a canonical lowercase UUID"))
		return
	}
	runnerID, ok := parseCanonicalUUID(query.Get("runner_id"))
	if !ok {
		controlError(w, r, invalidParam("runner_id", apierr.FieldInvalidFormat, "runner_id must be a canonical lowercase UUID"))
		return
	}

	if p.deps.Tx == nil {
		controlError(w, r, errUnavailable)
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
			controlError(w, r, invalidParam("scope_id", apierr.FieldInvalidFormat, "scope_id is not a valid scope"))
			return
		}
		controlError(w, r, err)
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

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
