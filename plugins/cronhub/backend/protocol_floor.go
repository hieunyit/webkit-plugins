package backend

import (
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	apierr "github.com/hieunyit/webkit/go/platform/errors"
)

// The runner protocol floor. Every runner of this release sends the capabilities below with every heartbeat, and a
// profile. A heartbeat without any of them comes from a runner that predates the protocol (or from a client that is
// not the runner): the center refuses it with 422 runner_protocol_too_old and records nothing from it, so a runner
// that cannot report what the center relies on never has a catalog, root mark, capability or profile stored. The
// server therefore reads catalog_root/1, catalog_digest/1, root_withheld/1, slots/1, long_run/1, cancel_signal/1 and,
// with local_schedule/1, local_overlap/1 and local_run_as/1 as always present and never gates on them.
const (
	codeRunnerProtocolTooOld = "runner_protocol_too_old"

	slotsCapability         = "slots/1"
	longRunCapability       = "long_run/1"
	cancelSignalCapability  = "cancel_signal/1"
	catalogDigestCapability = "catalog_digest/1"
	localOverlapCapability  = "local_overlap/1"
	localRunAsCapability    = "local_run_as/1"
)

func init() {
	apierr.Register(codeRunnerProtocolTooOld, http.StatusUnprocessableEntity, "Runner protocol is older than this server accepts")
}

// baselineCapabilities are advertised by every runner; localBaselineCapabilities by every runner that advertises
// local_schedule/1.
var (
	baselineCapabilities      = []string{slotsCapability, longRunCapability, cancelSignalCapability, catalogRootCapability, catalogDigestCapability, rootWithheldCapability}
	localBaselineCapabilities = []string{localOverlapCapability, localRunAsCapability}
)

// missingBaseline lists the baseline capabilities caps lacks (the Local ones only next to local_schedule/1).
func missingBaseline(caps []string) []string {
	var missing []string
	for _, c := range baselineCapabilities {
		if !slices.Contains(caps, c) {
			missing = append(missing, c)
		}
	}
	if slices.Contains(caps, localCapability) {
		for _, c := range localBaselineCapabilities {
			if !slices.Contains(caps, c) {
				missing = append(missing, c)
			}
		}
	}
	return missing
}

// protocolFloor returns the refusal of a heartbeat below the floor, nil when it meets it. The answer names only
// constants of this file (the missing capabilities and /profile), never anything the runner sent.
func protocolFloor(caps []string, profile *runnerProfile) *apierr.Error {
	missing := missingBaseline(caps)
	if len(missing) == 0 && profile != nil {
		return nil
	}
	capsMissing := len(missing) > 0
	if profile == nil {
		missing = append(missing, "profile")
	}
	e := apierr.New(codeRunnerProtocolTooOld).WithDetail("This runner is older than the server accepts, upgrade it. Missing: " + strings.Join(missing, ", ") + ". Nothing from the heartbeat was recorded.")
	if capsMissing {
		e.Fields = append(e.Fields, apierr.Field("/capabilities", apierr.FieldRequired, "Every runner of this release advertises the capabilities named in detail"))
	}
	if profile == nil {
		e.Fields = append(e.Fields, apierr.Field("/profile", apierr.FieldRequired, "A heartbeat carries the profile"))
	}
	return e
}

// storedFloor is the floor for a request that carries no capabilities of its own (local_sync): the capabilities of
// the last accepted heartbeat, as stored. A binding that never had one stores none and is refused too, so a
// runner below the floor cannot be refreshed to online (last_seen_at), receive grants or record holdings through
// the Local path. The profile is not checked: it is required of every accepted heartbeat and an empty one is valid.
func storedFloor(caps []string) *apierr.Error {
	missing := missingBaseline(caps)
	if len(missing) == 0 {
		return nil
	}
	e := apierr.New(codeRunnerProtocolTooOld).WithDetail("This runner is older than the server accepts, upgrade it. Missing: " + strings.Join(missing, ", ") + " in its last accepted heartbeat (none yet when it never sent one). Nothing from the sync was recorded.")
	e.Fields = append(e.Fields, apierr.Field("/capabilities", apierr.FieldRequired, "Every runner of this release advertises the capabilities named in detail"))
	return e
}

// Refusals below the floor are logged once a second per process with allowlisted keys: a fleet of old runners
// retries every heartbeat interval and must not flood the log. The record names the missing capabilities (constants
// of this file) and never the runner, the scope or the path.
var (
	floorLastLog atomic.Int64
	floorSkipped atomic.Int64
)

const floorLogEvery = time.Second

func logProtocolFloor(r *http.Request, e *apierr.Error) {
	log := unavailableLog.Load()
	if log == nil {
		return
	}
	now := time.Now().UnixNano()
	last := floorLastLog.Load()
	if now-last < int64(floorLogEvery) || !floorLastLog.CompareAndSwap(last, now) {
		floorSkipped.Add(1)
		return
	}
	log.Warn("cronhub: heartbeat below the runner protocol floor", "reason", codeRunnerProtocolTooOld, "method", r.Method,
		"err", e.Error(), "count", floorSkipped.Swap(0)+1)
}
