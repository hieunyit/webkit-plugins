package backend

import (
	"slices"
	"strings"
	"testing"
)

// The floor, pinned as literals: changing it is a protocol change and must show up here.
var (
	pinnedBaseline = []string{"slots/1", "long_run/1", "cancel_signal/1", "catalog_root/1", "catalog_digest/1", "root_withheld/1"}
	pinnedLocal    = []string{"local_schedule/1", "local_overlap/1", "local_run_as/1"}
)

func TestFloorConstantsPinned(t *testing.T) {
	if !slices.Equal(baselineCapabilities, pinnedBaseline) {
		t.Errorf("baselineCapabilities = %v, want %v", baselineCapabilities, pinnedBaseline)
	}
	if !slices.Equal(localBaselineCapabilities, pinnedLocal[1:]) {
		t.Errorf("localBaselineCapabilities = %v, want %v", localBaselineCapabilities, pinnedLocal[1:])
	}
	if localCapability != pinnedLocal[0] {
		t.Errorf("localCapability = %q, want %q", localCapability, pinnedLocal[0])
	}
}

func without(caps []string, drop ...string) []string {
	return slices.DeleteFunc(slices.Clone(caps), func(c string) bool { return slices.Contains(drop, c) })
}

// missingNamed returns the capabilities the refusal detail names after "Missing: ".
func missingNamed(detail string) []string {
	_, rest, _ := strings.Cut(detail, "Missing: ")
	list, _, _ := strings.Cut(rest, " in its last")
	return strings.Split(list, ", ")
}

// wantRefusal checks the refusal names exactly the missing capabilities and none of the present ones.
func wantRefusal(t *testing.T, caps, missing []string) {
	t.Helper()
	e := storedFloor(caps)
	if e == nil {
		t.Fatalf("storedFloor(%v) accepted, want refusal", caps)
	}
	if e.Code != codeRunnerProtocolTooOld {
		t.Fatalf("code = %q, want %q", e.Code, codeRunnerProtocolTooOld)
	}
	got := missingNamed(e.Detail)
	if len(got) != len(missing) {
		t.Errorf("detail names %v, want exactly %v", got, missing)
	}
	for _, m := range missing {
		if !slices.Contains(got, m) {
			t.Errorf("detail %q does not name %q", e.Detail, m)
		}
	}
	for _, c := range slices.Concat(pinnedBaseline, pinnedLocal) {
		if !slices.Contains(missing, c) && strings.Contains(e.Detail, c) {
			t.Errorf("detail %q names %q, which is not missing", e.Detail, c)
		}
	}
	if len(e.Fields) != 1 || e.Fields[0].Pointer != "/capabilities" {
		t.Errorf("fields = %+v, want one /capabilities field", e.Fields)
	}
}

func TestStoredFloor(t *testing.T) {
	full := slices.Concat(pinnedBaseline, pinnedLocal)

	accepted := map[string][]string{
		"baseline only":                          pinnedBaseline,
		"baseline with the local trio":           full,
		"extra unknown capability":               append(slices.Clone(pinnedBaseline), "future/9"),
		"local_overlap without local_schedule":   append(slices.Clone(pinnedBaseline), "local_overlap/1"),
		"local_run_as without local_schedule":    append(slices.Clone(pinnedBaseline), "local_run_as/1"),
		"both companions without local_schedule": append(slices.Clone(pinnedBaseline), "local_overlap/1", "local_run_as/1"),
	}
	for name, caps := range accepted {
		t.Run("accepted/"+name, func(t *testing.T) {
			if e := storedFloor(caps); e != nil {
				t.Fatalf("storedFloor(%v) = %v, want accepted", caps, e)
			}
		})
	}

	for _, drop := range pinnedBaseline {
		t.Run("missing/"+drop, func(t *testing.T) {
			wantRefusal(t, without(pinnedBaseline, drop), []string{drop})
		})
	}

	t.Run("local_schedule without local_overlap", func(t *testing.T) {
		wantRefusal(t, without(full, "local_overlap/1"), []string{"local_overlap/1"})
	})
	t.Run("local_schedule without local_run_as", func(t *testing.T) {
		wantRefusal(t, without(full, "local_run_as/1"), []string{"local_run_as/1"})
	})
	t.Run("local_schedule alone", func(t *testing.T) {
		wantRefusal(t, append(slices.Clone(pinnedBaseline), "local_schedule/1"), []string{"local_overlap/1", "local_run_as/1"})
	})

	for name, caps := range map[string][]string{
		"nil":     nil,
		"empty":   {},
		"invalid": {"", "not a capability", "slots"},
	} {
		t.Run("stored data/"+name, func(t *testing.T) {
			wantRefusal(t, caps, pinnedBaseline)
		})
	}
}
