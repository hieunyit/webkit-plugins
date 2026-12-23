package backend

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"

	"github.com/google/uuid"
	"github.com/hieunyit/webkit/go/module"
)

// Read-only incident tools. They authorize like the datasets and the HTTP reads: cronhub:read on the exact scope_id
// of the call, then a query pinned to that scope. Nothing is returned beyond what GET /cronhub/incidents serves
// (no logs, commands, secrets or event payloads), and no tool changes state.

var errInvalidToolArgs = errors.New("cronhub: invalid tool arguments")

type incidentToolArgs struct {
	ScopeID    string `json:"scope_id"`
	Status     string `json:"status"`
	Limit      int    `json:"limit"`
	IncidentID string `json:"incident_id"`
	JobID      string `json:"job_id"`
	RevisionID string `json:"revision_id"`
}

// decodeToolArgs reads one object with only the allowed keys: no repeated key, no unknown key, no trailing value.
func decodeToolArgs(raw json.RawMessage, allowed ...string) (incidentToolArgs, error) {
	var args incidentToolArgs
	if len(raw) > 512 {
		return args, errInvalidToolArgs
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return args, errInvalidToolArgs
	}
	seen := map[string]bool{}
	for dec.More() {
		tok, err := dec.Token()
		key, ok := tok.(string)
		if err != nil || !ok || !slices.Contains(allowed, key) || seen[key] {
			return args, errInvalidToolArgs
		}
		seen[key] = true
		switch key {
		case "scope_id":
			err = dec.Decode(&args.ScopeID)
		case "status":
			err = dec.Decode(&args.Status)
		case "limit":
			err = dec.Decode(&args.Limit)
		case "incident_id":
			err = dec.Decode(&args.IncidentID)
		case "job_id":
			err = dec.Decode(&args.JobID)
		case "revision_id":
			err = dec.Decode(&args.RevisionID)
		}
		if err != nil {
			return args, errInvalidToolArgs
		}
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim('}') {
		return args, errInvalidToolArgs
	}
	if _, err := dec.Token(); err != io.EOF {
		return args, errInvalidToolArgs
	}
	return args, nil
}

func canonicalUUID(s string) (uuid.UUID, error) {
	id, err := uuid.Parse(s)
	if err != nil || id == uuid.Nil || id.String() != s {
		return uuid.Nil, errInvalidToolArgs
	}
	return id, nil
}

func (p *Plugin) toolScopeCheck(ctx context.Context, scope uuid.UUID) error {
	actor, ok := module.ActorFrom(ctx)
	if !ok || actor.ID == uuid.Nil || p.deps.Authz == nil {
		return module.ErrPermissionDenied
	}
	if err := p.deps.Authz.Check(ctx, cronhubReadPermission, &module.ScopeRef{Module: "cronhub", Kind: cronhubScopeKind, ID: scope}); err != nil {
		return err
	}
	if p.deps.DB == nil {
		return errDBNotConfigured
	}
	return nil
}

func (p *Plugin) incidentListTool() module.MCPTool {
	return module.MCPTool{
		Name:        "list_incidents",
		Description: "List CronHub incidents of one group, newest first: kind, severity, status, subject name, first and last seen and occurrence count. Default status is open; at most 50 per call.",
		Permission:  cronhubReadPermission, ReadOnly: true,
		InputSchema: json.RawMessage(`{"type":"object","properties":{"scope_id":{"type":"string","format":"uuid","minLength":36,"maxLength":36},"status":{"type":"string","enum":["open","acknowledged","resolved"]},"limit":{"type":"integer","minimum":1,"maximum":50}},"required":["scope_id"],"additionalProperties":false}`),
		Validate: func(raw json.RawMessage) error {
			_, _, err := listToolArgs(raw)
			return err
		},
		Call: func(ctx context.Context, raw json.RawMessage) (any, error) {
			args, scope, err := listToolArgs(raw)
			if err != nil {
				return nil, err
			}
			if err := p.toolScopeCheck(ctx, scope); err != nil {
				return nil, err
			}
			var out json.RawMessage
			err = p.deps.DB.QueryRow(ctx, `SELECT coalesce(jsonb_agg(q.p ORDER BY q.seen DESC, q.id DESC),'[]'::jsonb) FROM (
 SELECT `+incidentPayload+` - 'detail' - 'scope_id' - 'version' AS p, n.first_seen_at AS seen, n.id FROM cronhub.incidents n
 WHERE n.scope_id=$1 AND n.status=$2 ORDER BY n.first_seen_at DESC, n.id DESC LIMIT $3) q`, scope, args.Status, args.Limit).Scan(&out)
			if err != nil {
				return nil, err
			}
			return map[string]any{"incidents": out}, nil
		},
	}
}

func listToolArgs(raw json.RawMessage) (incidentToolArgs, uuid.UUID, error) {
	args, err := decodeToolArgs(raw, "scope_id", "status", "limit")
	if err != nil {
		return args, uuid.Nil, err
	}
	scope, err := canonicalUUID(args.ScopeID)
	if err != nil {
		return args, uuid.Nil, err
	}
	if args.Status == "" {
		args.Status = incidentOpen
	}
	if !slices.Contains(incidentStatuses, args.Status) || args.Limit < 0 || args.Limit > 50 {
		return args, uuid.Nil, errInvalidToolArgs
	}
	if args.Limit == 0 {
		args.Limit = 20
	}
	return args, scope, nil
}

func (p *Plugin) incidentGetTool() module.MCPTool {
	return module.MCPTool{
		Name:        "get_incident",
		Description: "Read one CronHub incident of one group by id: kind, severity, status, subject name, first and last seen, occurrence count and lifecycle times.",
		Permission:  cronhubReadPermission, ReadOnly: true,
		InputSchema: json.RawMessage(`{"type":"object","properties":{"scope_id":{"type":"string","format":"uuid","minLength":36,"maxLength":36},"incident_id":{"type":"string","format":"uuid","minLength":36,"maxLength":36}},"required":["scope_id","incident_id"],"additionalProperties":false}`),
		Validate: func(raw json.RawMessage) error {
			_, _, err := getToolArgs(raw)
			return err
		},
		Call: func(ctx context.Context, raw json.RawMessage) (any, error) {
			scope, id, err := getToolArgs(raw)
			if err != nil {
				return nil, err
			}
			if err := p.toolScopeCheck(ctx, scope); err != nil {
				return nil, err
			}
			var out json.RawMessage
			// An incident of another scope is answered exactly like a missing one.
			err = p.deps.DB.QueryRow(ctx, `SELECT `+incidentPayload+` - 'detail' - 'scope_id' - 'version' FROM cronhub.incidents n WHERE n.scope_id=$1 AND n.id=$2`, scope, id).Scan(&out)
			if err != nil {
				return nil, toProblem(err)
			}
			return out, nil
		},
	}
}

func getToolArgs(raw json.RawMessage) (uuid.UUID, uuid.UUID, error) {
	args, err := decodeToolArgs(raw, "scope_id", "incident_id")
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	scope, err := canonicalUUID(args.ScopeID)
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	id, err := canonicalUUID(args.IncidentID)
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	return scope, id, nil
}
