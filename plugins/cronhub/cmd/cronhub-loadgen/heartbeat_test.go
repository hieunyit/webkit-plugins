package main

import (
	"encoding/json"
	"slices"
	"testing"
)

// The loadgen heartbeat, and the cross-host probe built from the same body, carry the capabilities and the profile the
// server's protocol floor requires; without them every heartbeat would be a 422 runner_protocol_too_old.
func TestHeartbeatBodyCarriesTheProtocolFloor(t *testing.T) {
	data, err := json.Marshal(heartbeatBody(binding{}, nil))
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Capabilities []string        `json:"capabilities"`
		Profile      json.RawMessage `json:"profile"`
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"slots/1", "long_run/1", "cancel_signal/1", "catalog_root/1", "catalog_digest/1", "root_withheld/1"} {
		if !slices.Contains(got.Capabilities, want) {
			t.Fatalf("capabilities %v lack %s", got.Capabilities, want)
		}
	}
	if string(got.Profile) != "{}" {
		t.Fatalf("profile %s, want {}", got.Profile)
	}
}
