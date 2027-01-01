package backend

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/hieunyit/webkit/go/module"
)

// originCases: the value, whether validInstallOrigin accepts it, and whether the JSON Schema pattern alone also lets it
// through (a port out of range is checked in Go only).
var installOriginCases = []struct {
	origin     string
	ok         bool
	schemaOnly bool // refused by Go, allowed by the pattern
}{
	{"https://cronhub.example.com", true, false},
	{"https://cronhub.example.com:8443", true, false},
	{"https://cronhub", true, false},
	{"https://a", true, false},
	{"https://10.20.30.40", true, false},
	{"https://10.20.30.40:443", true, false},
	{"https://my-host.sub-domain.example.org:65535", true, false},
	{"https://H0st.Example.COM", true, false},
	{"https://cronhub.example.com:1", true, false},

	{"", false, false}, // empty is valid for the setting (unset), but it is not an origin
	{"http://cronhub.example.com", false, false},
	{"HTTPS://cronhub.example.com", false, false},
	{"cronhub.example.com", false, false},
	{"//cronhub.example.com", false, false},
	{"https://", false, false},
	{"https://cronhub.example.com/", false, false},
	{"https://cronhub.example.com/api", false, false},
	{"https://cronhub.example.com?x=1", false, false},
	{"https://cronhub.example.com#frag", false, false},
	{"https://user@cronhub.example.com", false, false},
	{"https://user:pass@cronhub.example.com", false, false},
	{"https://cronhub.example.com:", false, false},
	{"https://cronhub.example.com:0", true, true},
	{"https://cronhub.example.com:65536", true, true},
	{"https://cronhub.example.com:99999", true, true},
	{"https://cronhub.example.com:08443", true, true},
	{"https://cronhub.example.com:443:443", false, false},
	{"https://cronhub.example.com:https", false, false},
	{"https://cronhub.example.com ", false, false},
	{" https://cronhub.example.com", false, false},
	{"https://cronhub .example.com", false, false},
	{"https://cronhub.example.com\n", false, false},
	{"https://cronhub.example.com\r\n", false, false},
	{"https://cronhub.example.com\t", false, false},
	{"https://cronhub.example.com;id", false, false},
	{"https://cronhub.example.com&&id", false, false},
	{"https://cronhub.example.com|id", false, false},
	{"https://cronhub.example.com`id`", false, false},
	{"https://cronhub.example.com$(id)", false, false},
	{"https://cronhub.example.com$HOME", false, false},
	{"https://cronhub.example.com'", false, false},
	{`https://cronhub.example.com"`, false, false},
	{`https://cronhub.example.com\`, false, false},
	{"https://cronhub.example.com*", false, false},
	{"https://cronhub.example.com>x", false, false},
	{"https://cronhub.example.com(", false, false},
	{"https://cronhub.example.com%41", false, false},
	{"https://[::1]", false, false},
	{"https://[::1]:8443", false, false},
	{"https://cronhub..example.com", false, false},
	{"https://.cronhub.example.com", false, false},
	{"https://cronhub.example.com.", false, false},
	{"https://-cronhub.example.com", false, false},
	{"https://cronhub-.example.com", false, false},
	{"https://cronhub_x.example.com", false, false},
	{"https://crónhub.example.com", false, false},
	{"https://cronhub.example.com‮", false, false},
	{"https://cronhub.example.com\x00", false, false},
	{"https://" + strings.Repeat("a", 64) + ".example.com", false, false},
	{"https://" + strings.Repeat("a.", 140) + "com", false, false},
}

func TestValidInstallOrigin(t *testing.T) {
	for _, tc := range installOriginCases {
		if got := validInstallOrigin(tc.origin); got != (tc.ok && !tc.schemaOnly) {
			t.Errorf("validInstallOrigin(%q) = %v", tc.origin, got)
		}
	}
}

// The core validates a PATCH with the schema alone, so the schema must refuse what validInstallOrigin refuses, except
// the checks that a pattern cannot make (the range of the port).
func TestInstallOriginSchemaPatternAgreesWithTheGoCheck(t *testing.T) {
	var def module.SettingDef
	for _, d := range installSettings() {
		if d.Key == settingInstallOrigin {
			def = d
		}
	}
	var schema struct {
		Type      string `json:"type"`
		MaxLength int    `json:"maxLength"`
		Pattern   string `json:"pattern"`
	}
	if err := json.Unmarshal(def.Schema, &schema); err != nil || schema.Type != "string" || schema.Pattern == "" || schema.MaxLength == 0 {
		t.Fatalf("schema = %s, %v", def.Schema, err)
	}
	re := regexp.MustCompile(schema.Pattern)
	if !re.MatchString("") || string(def.Default) != `""` {
		t.Fatal("the empty origin (use the page origin) must be valid and the default")
	}
	for _, tc := range installOriginCases {
		if tc.origin == "" {
			continue
		}
		allowed := re.MatchString(tc.origin) && len(tc.origin) <= schema.MaxLength
		if want := tc.ok; allowed != want {
			t.Errorf("schema on %q = %v, want %v", tc.origin, allowed, want)
		}
	}
}

func TestInstallOriginSettingIsReadBackOnlyWhenValid(t *testing.T) {
	for _, tc := range installOriginCases {
		p := &Plugin{deps: module.Deps{Settings: &fakeSettings{values: map[string]any{settingInstallOrigin: tc.origin}}}}
		s, err := p.readInstallSettings(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		want := ""
		if tc.ok && !tc.schemaOnly {
			want = tc.origin
		}
		if s.origin != want {
			t.Errorf("origin %q read back as %q, want %q", tc.origin, s.origin, want)
		}
	}
}
