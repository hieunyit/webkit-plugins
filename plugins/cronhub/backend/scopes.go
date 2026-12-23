package backend

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/hieunyit/webkit/go/module"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
)

const (
	scopesDefaultPageSize = 50
	scopesMaxPageSize     = 100
)

type scopeItem struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// listScopes answers GET /cronhub/scopes: the workspaces (cronhub_group scopes) on which the caller holds
// cronhub:read, so a user whose role is bound only to a workspace can pick one without core's group listing (which
// needs its own permission). An actor with the permission system-wide sees every workspace. The list is bounded
// (page_size <= 100, narrowed with q) and has_more tells when it was cut.
func (p *Plugin) listScopes(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	size := scopesDefaultPageSize
	if raw := query.Get("page_size"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > scopesMaxPageSize {
			controlError(w, r, invalidParam("page_size", apierr.FieldOutOfRange, "page_size must be between 1 and 100"))
			return
		}
		size = n
	}
	q := strings.TrimSpace(query.Get("q"))
	if len(q) > maxScopeQueryLen {
		controlError(w, r, invalidParam("q", apierr.FieldTooLong, "q is too long"))
		return
	}
	if p.deps.Authz == nil || p.deps.DB == nil {
		controlError(w, r, errUnavailable)
		return
	}
	set, err := p.deps.Authz.ScopeFilter(r.Context(), cronhubReadPermission, "cronhub."+cronhubScopeKind)
	if err != nil {
		controlError(w, r, errUnavailable)
		return
	}
	if !set.All && len(set.IDs) == 0 {
		controlError(w, r, &module.PermissionError{Permission: cronhubReadPermission})
		return
	}
	var ids []uuid.UUID
	if !set.All {
		ids = set.IDs
	}
	found, err := (&cronhubGroupScopeProvider{p: p}).search(r.Context(), q, size+1, ids)
	if err != nil {
		controlError(w, r, err)
		return
	}
	hasMore := len(found) > size
	if hasMore {
		found = found[:size]
	}
	items := make([]scopeItem, 0, len(found))
	for _, f := range found {
		items = append(items, scopeItem{ID: f.ID, Name: f.Name})
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "has_more": hasMore})
}
