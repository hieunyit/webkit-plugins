package backend

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/hieunyit/webkit/go/module"
)

// infoPlugin is the plugin of a longRunHarness with the install dependencies: the harness creates the workspace as a live
// group, and authz decides who holds cronhub:manage.
func (h *longRunHarness) infoPlugin(kit *installKit, authz module.Authz, values map[string]any) *Plugin {
	return &Plugin{install: kit, deps: module.Deps{DB: h.db, Authz: authz, Settings: &fakeSettings{values: values}}}
}

func installInfoGet(p *Plugin, query string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	p.installInfo(w, httptest.NewRequest(http.MethodGet, "/cronhub/install/info"+query, nil))
	return w
}

func TestInstallInfoNeedsManageOnTheExactWorkspace(t *testing.T) {
	h := newLongRunHarness(t)
	kit := installTestKit(t, 64)
	root := string(installTestCA(t, "root.pem"))
	q := "?scope_id=" + h.scope.String()

	t.Run("a manager gets the parameters", func(t *testing.T) {
		authz := &mockAuthz{}
		p := h.infoPlugin(kit, authz, map[string]any{settingInstallOrigin: "https://cronhub.example:8443", settingInstallCAPEM: "note\r\n" + root})
		w := installInfoGet(p, q)
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		var body map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		want := map[string]any{"available": true, "public": true, "runner_version": installTestVersion, "origin": "https://cronhub.example:8443", "ca_sha256": installRootSHA256}
		if len(body) != len(want) {
			t.Fatalf("body = %v", body)
		}
		for k, v := range want {
			if body[k] != v {
				t.Errorf("%s = %v, want %v", k, body[k], v)
			}
		}
		if authz.gotPerm != "cronhub:manage" {
			t.Fatalf("checked %q", authz.gotPerm)
		}
		if ref, ok := authz.gotScope.(*module.ScopeRef); !ok || ref.ID != h.scope || ref.Kind != cronhubScopeKind || ref.Module != "cronhub" {
			t.Fatalf("checked scope %+v: the exact workspace of the request", authz.gotScope)
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("Cache-Control = %q", w.Header().Get("Cache-Control"))
		}
		// The shell check over the served file gives the same fingerprint as info.
		ca := httptest.NewRecorder()
		p.serveInstallCA(ca, httptest.NewRequest(http.MethodGet, pathCA, nil))
		if got := installShellFingerprint(t, ca.Body.Bytes()); got != body["ca_sha256"] {
			t.Fatalf("ca.pem hashes to %s, info says %v", got, body["ca_sha256"])
		}
	})

	t.Run("without cronhub:manage it is 403", func(t *testing.T) {
		authz := &mockAuthz{err: &module.PermissionError{Permission: "cronhub:manage"}}
		w := installInfoGet(h.infoPlugin(kit, authz, nil), q)
		if w.Code != http.StatusForbidden || authz.gotPerm != "cronhub:manage" {
			t.Fatalf("%d (checked %q)", w.Code, authz.gotPerm)
		}
		if w.Body.Len() > 0 && json.Valid(w.Body.Bytes()) {
			var body map[string]any
			_ = json.Unmarshal(w.Body.Bytes(), &body)
			if _, leaked := body["ca_sha256"]; leaked {
				t.Fatal("a refused caller must learn nothing")
			}
		}
	})

	t.Run("a broken authorizer is 503, not 403", func(t *testing.T) {
		authz := &mockAuthz{err: http.ErrServerClosed}
		if w := installInfoGet(h.infoPlugin(kit, authz, nil), q); w.Code != http.StatusServiceUnavailable {
			t.Fatalf("%d", w.Code)
		}
		if w := installInfoGet(h.infoPlugin(kit, nil, nil), q); w.Code != http.StatusServiceUnavailable {
			t.Fatalf("without Authz: %d", w.Code)
		}
	})

	t.Run("an unknown workspace is 404", func(t *testing.T) {
		if w := installInfoGet(h.infoPlugin(kit, &mockAuthz{}, nil), "?scope_id="+uuid.NewString()); w.Code != http.StatusNotFound {
			t.Fatalf("%d", w.Code)
		}
	})

	t.Run("bad scope_id", func(t *testing.T) {
		p := h.infoPlugin(kit, &mockAuthz{}, nil)
		for _, query := range []string{"", "?scope_id=", "?scope_id=nope", "?scope_id=" + uuid.Nil.String(), "?scope_id=" + h.scope.String() + "&scope_id=" + h.scope.String(), "?scope_id=" + uuidUpper(h.scope)} {
			if w := installInfoGet(p, query); w.Code != http.StatusUnprocessableEntity {
				t.Errorf("%q: %d", query, w.Code)
			}
		}
	})

	t.Run("a deleted workspace is 404, though the caller may still hold the permission", func(t *testing.T) {
		deleteGroup(t, h.db, h.scope)
		if w := installInfoGet(h.infoPlugin(kit, &mockAuthz{}, nil), q); w.Code != http.StatusNotFound {
			t.Fatalf("%d", w.Code)
		}
		// Authorization comes first: a caller without the permission learns nothing about the workspace.
		denied := &mockAuthz{err: &module.PermissionError{Permission: "cronhub:manage"}}
		if w := installInfoGet(h.infoPlugin(kit, denied, nil), q); w.Code != http.StatusForbidden {
			t.Fatalf("denied caller on a deleted workspace: %d", w.Code)
		}
	})
}

func uuidUpper(id uuid.UUID) string {
	b := []byte(id.String())
	for i, c := range b {
		if c >= 'a' && c <= 'f' {
			b[i] = c - 32
		}
	}
	return string(b)
}

func TestInstallInfoReportsWhatIsOffOrBroken(t *testing.T) {
	h := newLongRunHarness(t)
	q := "?scope_id=" + h.scope.String()
	read := func(p *Plugin) map[string]any {
		t.Helper()
		w := installInfoGet(p, q)
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		var body map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return body
	}
	t.Run("empty runnerdist and the defaults", func(t *testing.T) {
		body := read(h.infoPlugin(loadInstallKit(nil, installTestVersion), &mockAuthz{}, nil))
		if len(body) != 2 || body["available"] != false || body["public"] != true {
			t.Fatalf("body = %v", body)
		}
	})
	t.Run("install_public=false is reported and info still answers", func(t *testing.T) {
		body := read(h.infoPlugin(installTestKit(t, 64), &mockAuthz{}, map[string]any{settingInstallPublic: false}))
		if body["public"] != false || body["available"] != true {
			t.Fatalf("body = %v", body)
		}
	})
	t.Run("an invalid origin and an invalid CA are not passed on", func(t *testing.T) {
		body := read(h.infoPlugin(installTestKit(t, 64), &mockAuthz{}, map[string]any{settingInstallOrigin: "https://h/x;id", settingInstallCAPEM: "not a certificate"}))
		if _, has := body["origin"]; has || body["origin_invalid"] != true {
			t.Fatalf("origin = %v, body = %v", body["origin"], body)
		}
		if _, has := body["ca_sha256"]; has || body["ca_invalid"] != true {
			t.Fatalf("body = %v", body)
		}
	})
	t.Run("a settings failure is 503", func(t *testing.T) {
		p := h.infoPlugin(installTestKit(t, 64), &mockAuthz{}, nil)
		p.deps.Settings = &fakeSettings{err: http.ErrServerClosed}
		if w := installInfoGet(p, q); w.Code != http.StatusServiceUnavailable {
			t.Fatalf("%d", w.Code)
		}
	})
}
