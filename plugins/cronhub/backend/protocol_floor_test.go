package backend

import (
	"slices"
	"strings"
	"testing"
)

// fullCaps is every capability a runner of this release advertises, with local_schedule/1 and its companions.
func fullCaps() []string {
	caps := slices.Clone(baselineCapabilities)
	return append(caps, localCapability, localOverlapCapability, localRunAsCapability)
}

func without(caps []string, drop string) []string {
	return slices.DeleteFunc(slices.Clone(caps), func(c string) bool { return c == drop })
}

func TestStoredFloor(t *testing.T) {
	cases := []struct {
		name    string
		caps    []string
		refused bool
		missing []string // capabilities the detail must name
	}{
		{name: "baseline only is accepted", caps: slices.Clone(baselineCapabilities)},
		{name: "baseline with local trio is accepted", caps: fullCaps()},
		{name: "extra unknown capability is accepted", caps: append(slices.Clone(baselineCapabilities), "future/9")},
		{name: "one baseline capability missing", caps: without(baselineCapabilities, slotsCapability), refused: true, missing: []string{slotsCapability}},
		{name: "each baseline capability is required", caps: without(baselineCapabilities, rootWithheldCapability), refused: true, missing: []string{rootWithheldCapability}},
		{name: "local_schedule without local_overlap", caps: without(fullCaps(), localOverlapCapability), refused: true, missing: []string{localOverlapCapability}},
		{name: "local_schedule without local_run_as", caps: without(fullCaps(), localRunAsCapability), refused: true, missing: []string{localRunAsCapability}},
		{name: "local_schedule alone", caps: append(slices.Clone(baselineCapabilities), localCapability), refused: true, missing: []string{localOverlapCapability, localRunAsCapability}},
		{name: "local companions without local_schedule are not required", caps: slices.Clone(baselineCapabilities)},
		{name: "nil stored capabilities", caps: nil, refused: true, missing: baselineCapabilities},
		{name: "empty stored capabilities", caps: []string{}, refused: true, missing: baselineCapabilities},
		{name: "invalid stored data", caps: []string{"", "not a capability", "slots"}, refused: true, missing: baselineCapabilities},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := storedFloor(tc.caps)
			if !tc.refused {
				if e != nil {
					t.Fatalf("storedFloor(%v) = %v, want accepted", tc.caps, e)
				}
				return
			}
			if e == nil {
				t.Fatalf("storedFloor(%v) accepted, want refusal", tc.caps)
			}
			if e.Code != codeRunnerProtocolTooOld {
				t.Fatalf("code = %q, want %q", e.Code, codeRunnerProtocolTooOld)
			}
			for _, m := range tc.missing {
				if !strings.Contains(e.Detail, m) {
					t.Errorf("detail %q does not name %q", e.Detail, m)
				}
			}
			if len(e.Fields) != 1 || e.Fields[0].Pointer != "/capabilities" {
				t.Errorf("fields = %+v, want one /capabilities field", e.Fields)
			}
		})
	}
}
