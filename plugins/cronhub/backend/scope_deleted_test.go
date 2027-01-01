package backend

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hieunyit/webkit/go/module"
)

func TestScopeDeletedPayloadFilter(t *testing.T) {
	id := uuid.New()
	for _, tc := range []struct {
		name string
		data string
		want bool
	}{
		{"iam group", `{"module":"iam","kind":"group","id":"` + id.String() + `"}`, true},
		{"extra fields are ignored", `{"module":"iam","kind":"group","id":"` + id.String() + `","x":1}`, true},
		{"another kind of iam", `{"module":"iam","kind":"user","id":"` + id.String() + `"}`, false},
		{"another module, same kind", `{"module":"inventory","kind":"group","id":"` + id.String() + `"}`, false},
		{"a cronhub scope", `{"module":"cronhub","kind":"cronhub_group","id":"` + id.String() + `"}`, false},
		{"case matters", `{"module":"IAM","kind":"Group","id":"` + id.String() + `"}`, false},
		{"id is not a uuid", `{"module":"iam","kind":"group","id":"nope"}`, false},
		{"id missing", `{"module":"iam","kind":"group"}`, false},
		{"nil uuid", `{"module":"iam","kind":"group","id":"` + uuid.Nil.String() + `"}`, false},
		{"not json", `not json`, false},
		{"empty", ``, false},
		{"array", `[]`, false},
	} {
		got, ok := scopeDeletedID(json.RawMessage(tc.data))
		if ok != tc.want || (ok && got != id) {
			t.Errorf("%s: scopeDeletedID = %v, %v, want ok=%v", tc.name, got, ok, tc.want)
		}
	}
}

// A payload the plugin does not own is acknowledged without touching the database (a nil Tx would fail otherwise).
func TestScopeDeletedHandlerIgnoresOtherScopes(t *testing.T) {
	p := &Plugin{}
	for _, data := range []string{`{"module":"inventory","kind":"group","id":"` + uuid.NewString() + `"}`, `garbage`} {
		if err := p.onScopeDeleted(t.Context(), module.Event{Type: scopeDeletedEvent, Data: json.RawMessage(data)}); err != nil {
			t.Fatalf("ignored payload %q: %v", data, err)
		}
	}
	// A group of ours with no database is retried, never dropped.
	data := json.RawMessage(`{"module":"iam","kind":"group","id":"` + uuid.NewString() + `"}`)
	if err := p.onScopeDeleted(t.Context(), module.Event{Data: data}); !errors.Is(err, errUnavailable) {
		t.Fatalf("no transaction runner: %v, want errUnavailable", err)
	}
}

func TestScopeDeletedSubscriptionAndGroupScope(t *testing.T) {
	subs := (&Plugin{}).Events()
	if len(subs) != 1 || subs[0].Event != "scope.deleted" || subs[0].Name == "" || subs[0].Handle == nil {
		t.Fatalf("subscriptions = %+v", subs)
	}
	gs, ok := (&Plugin{}).Extensions().Scope[0].(module.GroupScope)
	if !ok || !gs.GroupScope() {
		t.Fatal("the cronhub_group provider must declare itself a group scope")
	}
	registered := false
	for _, a := range (&Plugin{}).AuditActions() {
		registered = registered || a.Code == scopeDeletedAction
	}
	if !registered {
		t.Fatalf("%s is not a declared audit action", scopeDeletedAction)
	}
}
