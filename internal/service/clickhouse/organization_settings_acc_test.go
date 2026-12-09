package clickhouse_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
)

// The organization settings acceptance tests run the real Terraform CLI against a local mock of the organization
// endpoint: turning PCI compliance on needs an Enterprise organization, and flipping it on a shared development
// organization would change its compliance posture. The mock records the raw PATCH bodies, so the tests can assert
// that an unconfigured pci_enabled is never sent. testAccClickHousePreCheck is deliberately not used: these tests
// are hermetic and need no ClickHouse Cloud credentials.

const orgSettingsAccOrgID = "bbbbbbbb-0000-0000-0000-000000000000"

type orgSettingsMockAPI struct {
	t *testing.T

	mu          sync.Mutex
	org         api.OrgResult
	patchBodies []map[string]json.RawMessage

	server *httptest.Server
}

func newOrgSettingsMockAPI(t *testing.T, coreDumps, pci bool) *orgSettingsMockAPI {
	t.Helper()
	m := &orgSettingsMockAPI{
		t: t,
		org: api.OrgResult{
			ID:              orgSettingsAccOrgID,
			Name:            "tf-acc-org-settings",
			EnableCoreDumps: &coreDumps,
			IsPCIEnabled:    &pci,
		},
	}
	m.server = httptest.NewServer(http.HandlerFunc(m.handle))
	t.Cleanup(m.server.Close)
	return m
}

func (m *orgSettingsMockAPI) handle(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if r.URL.Path != "/organizations/"+orgSettingsAccOrgID {
		m.t.Errorf("unexpected request path %s %s", r.Method, r.URL.Path)
		http.Error(w, "unexpected path", http.StatusNotFound)
		return
	}

	switch r.Method {
	case http.MethodGet:
		writeByocResult(w, m.org)
	case http.MethodPatch:
		body, err := io.ReadAll(r.Body)
		if err != nil {
			m.t.Errorf("failed to read organization PATCH payload: %s", err)
			http.Error(w, "invalid payload", http.StatusBadRequest)
			return
		}
		var rawBody map[string]json.RawMessage
		if err := json.Unmarshal(body, &rawBody); err != nil {
			m.t.Errorf("organization PATCH payload is not a JSON object: %s", err)
			http.Error(w, "invalid payload", http.StatusBadRequest)
			return
		}
		var update api.OrganizationUpdate
		if err := json.Unmarshal(body, &update); err != nil {
			m.t.Errorf("invalid organization PATCH payload: %s", err)
			http.Error(w, "invalid payload", http.StatusBadRequest)
			return
		}
		m.patchBodies = append(m.patchBodies, rawBody)
		if update.EnableCoreDumps != nil {
			v := *update.EnableCoreDumps
			m.org.EnableCoreDumps = &v
		}
		if update.IsPCIEnabled != nil {
			v := *update.IsPCIEnabled
			m.org.IsPCIEnabled = &v
		}
		writeByocResult(w, m.org)
	default:
		m.t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		http.Error(w, "unexpected request", http.StatusNotFound)
	}
}

// checkLastPatchPCI checks that the last PATCH body sent isPciEnabled with the given JSON value.
func (m *orgSettingsMockAPI) checkLastPatchPCI(want string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		m.mu.Lock()
		defer m.mu.Unlock()
		if len(m.patchBodies) == 0 {
			return fmt.Errorf("no organization PATCH was sent, want one with isPciEnabled=%s", want)
		}
		last := m.patchBodies[len(m.patchBodies)-1]
		got, ok := last["isPciEnabled"]
		if !ok {
			return fmt.Errorf("last organization PATCH has no isPciEnabled key, want %s", want)
		}
		if string(got) != want {
			return fmt.Errorf("last organization PATCH has isPciEnabled=%s, want %s", got, want)
		}
		return nil
	}
}

// checkNoPatchPCI checks that no PATCH body so far carried the isPciEnabled key.
func (m *orgSettingsMockAPI) checkNoPatchPCI(*terraform.State) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, body := range m.patchBodies {
		if v, ok := body["isPciEnabled"]; ok {
			return fmt.Errorf("organization PATCH #%d sent isPciEnabled=%s, want the key left out", i+1, v)
		}
	}
	return nil
}

// checkPatchCount checks how many PATCH requests the mock received, so that checkNoPatchPCI is not vacuous.
func (m *orgSettingsMockAPI) checkPatchCount(want int) resource.TestCheckFunc {
	return func(*terraform.State) error {
		m.mu.Lock()
		defer m.mu.Unlock()
		if got := len(m.patchBodies); got != want {
			return fmt.Errorf("organization PATCH requests = %d, want %d", got, want)
		}
		return nil
	}
}

// checkOrgPCI checks the PCI setting of the mock organization.
func (m *orgSettingsMockAPI) checkOrgPCI(want bool) resource.TestCheckFunc {
	return func(*terraform.State) error {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.org.IsPCIEnabled == nil {
			return fmt.Errorf("mock organization has no isPciEnabled, want %v", want)
		}
		if *m.org.IsPCIEnabled != want {
			return fmt.Errorf("mock organization has isPciEnabled=%v, want %v", *m.org.IsPCIEnabled, want)
		}
		return nil
	}
}

func orgSettingsAccProviderConfig(apiURL string) string {
	return fmt.Sprintf(`
provider "clickhouse" {
  api_url         = %q
  organization_id = %q
  token_key       = "mock-key"
  token_secret    = "mock-secret"
}
`, apiURL, orgSettingsAccOrgID)
}

func TestAccOrganizationSettingsResourcePCI(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless env 'TF_ACC' is set")
	}

	mock := newOrgSettingsMockAPI(t, true, false)
	const resourceName = "clickhouse_organization_settings.test"

	config := func(pci bool) string {
		return orgSettingsAccProviderConfig(mock.server.URL) + fmt.Sprintf(`
resource "clickhouse_organization_settings" "test" {
  core_dumps_enabled = true
  pci_enabled        = %t
}
`, pci)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             mock.checkOrgPCI(false),
		Steps: []resource.TestStep{
			{
				Config: config(true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "pci_enabled", "true"),
					resource.TestCheckResourceAttr(resourceName, "id", orgSettingsAccOrgID),
					mock.checkLastPatchPCI("true"),
					mock.checkOrgPCI(true),
				),
			},
			{
				Config:   config(true),
				PlanOnly: true,
			},
			{
				Config: config(false),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "pci_enabled", "false"),
					mock.checkLastPatchPCI("false"),
					mock.checkOrgPCI(false),
				),
			},
			{
				Config:   config(false),
				PlanOnly: true,
			},
			{
				Config:            config(false),
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateId:     orgSettingsAccOrgID,
				ImportStateVerify: true,
			},
		},
	})
}

// An organization whose PCI setting is not in the configuration keeps it: Terraform shows the value and never
// sends it, on create or on update.
func TestAccOrganizationSettingsResourcePCIUnmanaged(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless env 'TF_ACC' is set")
	}

	mock := newOrgSettingsMockAPI(t, true, true)
	const resourceName = "clickhouse_organization_settings.test"

	config := func(coreDumps bool) string {
		return orgSettingsAccProviderConfig(mock.server.URL) + fmt.Sprintf(`
resource "clickhouse_organization_settings" "test" {
  core_dumps_enabled = %t
}
`, coreDumps)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             mock.checkOrgPCI(true),
		Steps: []resource.TestStep{
			{
				Config: config(false),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "core_dumps_enabled", "false"),
					resource.TestCheckResourceAttr(resourceName, "pci_enabled", "true"),
					mock.checkPatchCount(1),
					mock.checkNoPatchPCI,
				),
			},
			{
				Config: config(true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "core_dumps_enabled", "true"),
					resource.TestCheckResourceAttr(resourceName, "pci_enabled", "true"),
					mock.checkPatchCount(2),
					mock.checkNoPatchPCI,
				),
			},
			{
				Config:   config(true),
				PlanOnly: true,
			},
		},
	})
}
