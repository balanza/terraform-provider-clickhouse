package api

import (
	"encoding/json"
	"testing"
)

func TestOrgResultUnmarshalsCapabilities(t *testing.T) {
	var withCap OrgResult
	if err := json.Unmarshal([]byte(`{"id":"o1","capabilities":{"snapshots":true}}`), &withCap); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if withCap.Capabilities == nil || withCap.Capabilities.Snapshots == nil || !*withCap.Capabilities.Snapshots {
		t.Errorf("capabilities.snapshots = %+v, want a pointer to true", withCap.Capabilities)
	}

	// An API version predating the field omits capabilities entirely — it must stay nil so the plan-time gate
	// treats it as "unknown" rather than "ineligible".
	var without OrgResult
	if err := json.Unmarshal([]byte(`{"id":"o1"}`), &without); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if without.Capabilities != nil {
		t.Errorf("capabilities = %+v, want nil when absent from the response", without.Capabilities)
	}
}

// The organization payload carries both accountId and its deprecated alias
// accountName; decoding must read accountId.
func TestOrgResultUnmarshalsByocConfigAccountId(t *testing.T) {
	payload := `{
		"id": "o1",
		"byocConfig": [{
			"id": "byoc-1",
			"state": "ready",
			"accountId": "123456789012",
			"accountName": "123456789012",
			"regionId": "us-east-1",
			"cloudProvider": "aws",
			"displayName": "prod"
		}]
	}`
	var org OrgResult
	if err := json.Unmarshal([]byte(payload), &org); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(org.ByocConfig) != 1 {
		t.Fatalf("byocConfig length = %d, want 1", len(org.ByocConfig))
	}
	if got := org.ByocConfig[0].AccountId; got != "123456789012" {
		t.Errorf("accountId = %q, want 123456789012", got)
	}
}

func TestOrgResultUnmarshalsIsPciEnabled(t *testing.T) {
	tests := []struct {
		name    string
		payload string
		want    *bool
	}{
		{name: "true", payload: `{"id":"o1","isPciEnabled":true}`, want: boolPtr(true)},
		{name: "false", payload: `{"id":"o1","isPciEnabled":false}`, want: boolPtr(false)},
		{name: "absent", payload: `{"id":"o1"}`, want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var org OrgResult
			if err := json.Unmarshal([]byte(tt.payload), &org); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			switch {
			case tt.want == nil && org.IsPCIEnabled != nil:
				t.Errorf("isPciEnabled = %v, want nil when absent from the response", *org.IsPCIEnabled)
			case tt.want != nil && org.IsPCIEnabled == nil:
				t.Errorf("isPciEnabled = nil, want a pointer to %v", *tt.want)
			case tt.want != nil && *org.IsPCIEnabled != *tt.want:
				t.Errorf("isPciEnabled = %v, want %v", *org.IsPCIEnabled, *tt.want)
			}
		})
	}
}

// A nil IsPCIEnabled must leave the key out of the PATCH body, so that an unconfigured pci_enabled never turns PCI
// compliance off; false must still be sent.
func TestOrganizationUpdateMarshalsIsPciEnabledOnlyWhenSet(t *testing.T) {
	tests := []struct {
		name    string
		update  OrganizationUpdate
		present bool
		want    string
	}{
		{name: "unset", update: OrganizationUpdate{}, present: false},
		{name: "false", update: OrganizationUpdate{IsPCIEnabled: boolPtr(false)}, present: true, want: "false"},
		{name: "true", update: OrganizationUpdate{IsPCIEnabled: boolPtr(true)}, present: true, want: "true"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body, err := json.Marshal(tt.update)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			var raw map[string]json.RawMessage
			if err := json.Unmarshal(body, &raw); err != nil {
				t.Fatalf("unmarshal %s: %v", body, err)
			}
			got, ok := raw["isPciEnabled"]
			if ok != tt.present {
				t.Fatalf("isPciEnabled present = %v, want %v in %s", ok, tt.present, body)
			}
			if ok && string(got) != tt.want {
				t.Errorf("isPciEnabled = %s, want %s", got, tt.want)
			}
		})
	}
}
