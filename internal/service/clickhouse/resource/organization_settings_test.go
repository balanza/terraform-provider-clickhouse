package resource

import (
	"context"
	"testing"

	"github.com/gojuno/minimock/v3"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service/clickhouse/resource/models"
)

const orgSettingsTestOrgID = "org-1"

func TestOrganizationSettingsResource_Schema(t *testing.T) {
	r := &OrganizationSettingsResource{}
	req := resource.SchemaRequest{}
	resp := &resource.SchemaResponse{}

	r.Schema(context.Background(), req, resp)

	if resp.Schema.Attributes == nil {
		t.Error("Expected schema attributes to be set")
	}

	if _, ok := resp.Schema.Attributes["id"]; !ok {
		t.Error("Expected 'id' attribute in schema")
	}

	if _, ok := resp.Schema.Attributes["core_dumps_enabled"]; !ok {
		t.Error("Expected 'core_dumps_enabled' attribute in schema")
	}

	pci, ok := resp.Schema.Attributes["pci_enabled"].(schema.BoolAttribute)
	if !ok {
		t.Fatalf("Expected 'pci_enabled' to be a schema.BoolAttribute, got %T", resp.Schema.Attributes["pci_enabled"])
	}
	if !pci.Optional || !pci.Computed {
		t.Errorf("Expected 'pci_enabled' to be Optional and Computed, got Optional=%v Computed=%v", pci.Optional, pci.Computed)
	}
}

// orgSettingsHarness builds the framework requests of the resource from models, and mocks its client.
type orgSettingsHarness struct {
	t      *testing.T
	ctx    context.Context
	schema schema.Schema
	client *api.ClientMock
	r      *OrganizationSettingsResource
}

func newOrgSettingsHarness(t *testing.T) *orgSettingsHarness {
	t.Helper()
	ctx := context.Background()
	r := &OrganizationSettingsResource{}
	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	if schemaResp.Diagnostics.HasError() {
		t.Fatalf("schema: %v", schemaResp.Diagnostics)
	}
	client := api.NewClientMock(minimock.NewController(t))
	r.client = client
	return &orgSettingsHarness{t: t, ctx: ctx, schema: schemaResp.Schema, client: client, r: r}
}

func (h *orgSettingsHarness) null() tftypes.Value {
	return tftypes.NewValue(h.schema.Type().TerraformType(h.ctx), nil)
}

func (h *orgSettingsHarness) raw(m models.OrganizationSettingsResourceModel) tftypes.Value {
	h.t.Helper()
	s := tfsdk.State{Schema: h.schema, Raw: h.null()}
	if diags := s.Set(h.ctx, m); diags.HasError() {
		h.t.Fatalf("encoding model: %v", diags)
	}
	return s.Raw
}

func (h *orgSettingsHarness) plan(m models.OrganizationSettingsResourceModel) tfsdk.Plan {
	return tfsdk.Plan{Schema: h.schema, Raw: h.raw(m)}
}

func (h *orgSettingsHarness) config(m models.OrganizationSettingsResourceModel) tfsdk.Config {
	return tfsdk.Config{Schema: h.schema, Raw: h.raw(m)}
}

func (h *orgSettingsHarness) state(m models.OrganizationSettingsResourceModel) tfsdk.State {
	return tfsdk.State{Schema: h.schema, Raw: h.raw(m)}
}

func (h *orgSettingsHarness) nullState() tfsdk.State {
	return tfsdk.State{Schema: h.schema, Raw: h.null()}
}

// expectPatch records every PATCH payload and answers with response.
func (h *orgSettingsHarness) expectPatch(response api.OrgResult) *[]api.OrganizationUpdate {
	var calls []api.OrganizationUpdate
	h.client.UpdateOrganizationMock.Set(func(_ context.Context, u api.OrganizationUpdate) (*api.OrgResult, error) {
		calls = append(calls, u)
		return &response, nil
	})
	return &calls
}

func (h *orgSettingsHarness) expectGet(response api.OrgResult) {
	h.client.GetOrganizationMock.Times(1).Return(&response, nil)
}

// orgConfig is a configuration: id is computed and therefore null.
func orgConfig(coreDumps, pci types.Bool) models.OrganizationSettingsResourceModel {
	return models.OrganizationSettingsResourceModel{ID: types.StringNull(), CoreDumpsEnabled: coreDumps, PCIEnabled: pci}
}

// orgPlanned is a planned create: id is not known yet.
func orgPlanned(coreDumps, pci types.Bool) models.OrganizationSettingsResourceModel {
	return models.OrganizationSettingsResourceModel{ID: types.StringUnknown(), CoreDumpsEnabled: coreDumps, PCIEnabled: pci}
}

// orgStored is a model of an existing resource, in state or in an update plan.
func orgStored(coreDumps, pci types.Bool) models.OrganizationSettingsResourceModel {
	return models.OrganizationSettingsResourceModel{ID: types.StringValue(orgSettingsTestOrgID), CoreDumpsEnabled: coreDumps, PCIEnabled: pci}
}

func requirePCIUpdate(t *testing.T, calls []api.OrganizationUpdate, want *bool) api.OrganizationUpdate {
	t.Helper()
	if len(calls) != 1 {
		t.Fatalf("UpdateOrganization calls = %d, want 1", len(calls))
	}
	got := calls[0].IsPCIEnabled
	switch {
	case want == nil && got != nil:
		t.Errorf("PATCH isPciEnabled = %v, want it left out", *got)
	case want != nil && got == nil:
		t.Errorf("PATCH isPciEnabled left out, want %v", *want)
	case want != nil && *got != *want:
		t.Errorf("PATCH isPciEnabled = %v, want %v", *got, *want)
	}
	return calls[0]
}

func requireBool(t *testing.T, name string, got, want types.Bool) {
	t.Helper()
	if !got.Equal(want) {
		t.Errorf("%s = %s, want %s", name, got, want)
	}
}

func TestOrganizationSettingsResource_ModifyPlanPCI(t *testing.T) {
	run := func(h *orgSettingsHarness, plan, config models.OrganizationSettingsResourceModel) models.OrganizationSettingsResourceModel {
		h.t.Helper()
		req := resource.ModifyPlanRequest{
			State:  h.nullState(),
			Plan:   h.plan(plan),
			Config: h.config(config),
		}
		resp := &resource.ModifyPlanResponse{Plan: req.Plan}
		h.r.ModifyPlan(h.ctx, req, resp)
		if resp.Diagnostics.HasError() {
			h.t.Fatalf("ModifyPlan: %v", resp.Diagnostics)
		}
		var got models.OrganizationSettingsResourceModel
		if diags := resp.Plan.Get(h.ctx, &got); diags.HasError() {
			h.t.Fatalf("decoding plan: %v", diags)
		}
		return got
	}

	t.Run("pci_enabled not configured: plan shows the organization's value", func(t *testing.T) {
		h := newOrgSettingsHarness(t)
		h.expectGet(api.OrgResult{ID: orgSettingsTestOrgID, EnableCoreDumps: boolPtr(false), IsPCIEnabled: boolPtr(true)})

		got := run(h, orgPlanned(types.BoolValue(true), types.BoolUnknown()), orgConfig(types.BoolValue(true), types.BoolNull()))

		requireBool(t, "pci_enabled", got.PCIEnabled, types.BoolValue(true))
		requireBool(t, "core_dumps_enabled", got.CoreDumpsEnabled, types.BoolValue(true))
	})

	t.Run("pci_enabled configured false: no GET, plan keeps false", func(t *testing.T) {
		h := newOrgSettingsHarness(t)

		got := run(h, orgPlanned(types.BoolValue(true), types.BoolValue(false)), orgConfig(types.BoolValue(true), types.BoolValue(false)))

		requireBool(t, "pci_enabled", got.PCIEnabled, types.BoolValue(false))
	})

	t.Run("pci_enabled unknown in config: no GET, plan stays unknown", func(t *testing.T) {
		h := newOrgSettingsHarness(t)

		got := run(h, orgPlanned(types.BoolValue(true), types.BoolUnknown()), orgConfig(types.BoolValue(true), types.BoolUnknown()))

		requireBool(t, "pci_enabled", got.PCIEnabled, types.BoolUnknown())
	})
}

func TestOrganizationSettingsResource_CreatePCI(t *testing.T) {
	run := func(h *orgSettingsHarness, plan, config models.OrganizationSettingsResourceModel) models.OrganizationSettingsResourceModel {
		h.t.Helper()
		req := resource.CreateRequest{Plan: h.plan(plan), Config: h.config(config)}
		resp := &resource.CreateResponse{State: h.nullState()}
		h.r.Create(h.ctx, req, resp)
		if resp.Diagnostics.HasError() {
			h.t.Fatalf("Create: %v", resp.Diagnostics)
		}
		var got models.OrganizationSettingsResourceModel
		if diags := resp.State.Get(h.ctx, &got); diags.HasError() {
			h.t.Fatalf("decoding state: %v", diags)
		}
		return got
	}

	t.Run("configured true: PATCH sends true", func(t *testing.T) {
		h := newOrgSettingsHarness(t)
		calls := h.expectPatch(api.OrgResult{ID: orgSettingsTestOrgID, EnableCoreDumps: boolPtr(false), IsPCIEnabled: boolPtr(true)})

		got := run(h, orgPlanned(types.BoolUnknown(), types.BoolValue(true)), orgConfig(types.BoolNull(), types.BoolValue(true)))

		requirePCIUpdate(t, *calls, boolPtr(true))
		requireBool(t, "pci_enabled", got.PCIEnabled, types.BoolValue(true))
		if got.ID.ValueString() != orgSettingsTestOrgID {
			t.Errorf("id = %s, want %s", got.ID, orgSettingsTestOrgID)
		}
	})

	t.Run("configured false: PATCH sends false", func(t *testing.T) {
		h := newOrgSettingsHarness(t)
		calls := h.expectPatch(api.OrgResult{ID: orgSettingsTestOrgID, EnableCoreDumps: boolPtr(false), IsPCIEnabled: boolPtr(false)})

		got := run(h, orgPlanned(types.BoolUnknown(), types.BoolValue(false)), orgConfig(types.BoolNull(), types.BoolValue(false)))

		requirePCIUpdate(t, *calls, boolPtr(false))
		requireBool(t, "pci_enabled", got.PCIEnabled, types.BoolValue(false))
	})

	t.Run("not configured but filled in plan: PATCH leaves it out", func(t *testing.T) {
		h := newOrgSettingsHarness(t)
		// The organization changed since the plan was made: the state must take the response value.
		calls := h.expectPatch(api.OrgResult{ID: orgSettingsTestOrgID, EnableCoreDumps: boolPtr(true), IsPCIEnabled: boolPtr(false)})

		got := run(h, orgPlanned(types.BoolValue(true), types.BoolValue(true)), orgConfig(types.BoolValue(true), types.BoolNull()))

		update := requirePCIUpdate(t, *calls, nil)
		if update.EnableCoreDumps == nil || !*update.EnableCoreDumps {
			t.Errorf("PATCH enableCoreDumps = %v, want true", update.EnableCoreDumps)
		}
		requireBool(t, "pci_enabled", got.PCIEnabled, types.BoolValue(false))
	})

	t.Run("nothing configured: GET instead of PATCH", func(t *testing.T) {
		h := newOrgSettingsHarness(t)
		h.expectGet(api.OrgResult{ID: orgSettingsTestOrgID, EnableCoreDumps: boolPtr(true), IsPCIEnabled: boolPtr(true)})

		got := run(h, orgPlanned(types.BoolUnknown(), types.BoolUnknown()), orgConfig(types.BoolNull(), types.BoolNull()))

		requireBool(t, "pci_enabled", got.PCIEnabled, types.BoolValue(true))
		requireBool(t, "core_dumps_enabled", got.CoreDumpsEnabled, types.BoolValue(true))
	})

	t.Run("response without isPciEnabled: state is null, not unknown", func(t *testing.T) {
		h := newOrgSettingsHarness(t)
		calls := h.expectPatch(api.OrgResult{ID: orgSettingsTestOrgID, EnableCoreDumps: boolPtr(true)})

		got := run(h, orgPlanned(types.BoolValue(true), types.BoolUnknown()), orgConfig(types.BoolValue(true), types.BoolNull()))

		requirePCIUpdate(t, *calls, nil)
		requireBool(t, "pci_enabled", got.PCIEnabled, types.BoolNull())
	})
}

func TestOrganizationSettingsResource_UpdatePCI(t *testing.T) {
	run := func(h *orgSettingsHarness, state, plan, config models.OrganizationSettingsResourceModel) models.OrganizationSettingsResourceModel {
		h.t.Helper()
		req := resource.UpdateRequest{State: h.state(state), Plan: h.plan(plan), Config: h.config(config)}
		resp := &resource.UpdateResponse{State: req.State}
		h.r.Update(h.ctx, req, resp)
		if resp.Diagnostics.HasError() {
			h.t.Fatalf("Update: %v", resp.Diagnostics)
		}
		var got models.OrganizationSettingsResourceModel
		if diags := resp.State.Get(h.ctx, &got); diags.HasError() {
			h.t.Fatalf("decoding state: %v", diags)
		}
		return got
	}

	t.Run("planned true: PATCH sends true", func(t *testing.T) {
		h := newOrgSettingsHarness(t)
		calls := h.expectPatch(api.OrgResult{ID: orgSettingsTestOrgID, EnableCoreDumps: boolPtr(true), IsPCIEnabled: boolPtr(true)})

		got := run(h,
			orgStored(types.BoolValue(true), types.BoolValue(false)),
			orgStored(types.BoolValue(true), types.BoolValue(true)),
			orgConfig(types.BoolValue(true), types.BoolValue(true)))

		requirePCIUpdate(t, *calls, boolPtr(true))
		requireBool(t, "pci_enabled", got.PCIEnabled, types.BoolValue(true))
	})

	t.Run("not configured, other attribute changed: PATCH leaves it out", func(t *testing.T) {
		h := newOrgSettingsHarness(t)
		calls := h.expectPatch(api.OrgResult{ID: orgSettingsTestOrgID, EnableCoreDumps: boolPtr(false), IsPCIEnabled: boolPtr(true)})

		got := run(h,
			orgStored(types.BoolValue(true), types.BoolValue(true)),
			orgStored(types.BoolValue(false), types.BoolUnknown()),
			orgConfig(types.BoolValue(false), types.BoolNull()))

		update := requirePCIUpdate(t, *calls, nil)
		if update.EnableCoreDumps == nil || *update.EnableCoreDumps {
			t.Errorf("PATCH enableCoreDumps = %v, want false", update.EnableCoreDumps)
		}
		requireBool(t, "pci_enabled", got.PCIEnabled, types.BoolValue(true))
	})
}

func TestOrganizationSettingsResource_ReadPCI(t *testing.T) {
	run := func(h *orgSettingsHarness, state models.OrganizationSettingsResourceModel) models.OrganizationSettingsResourceModel {
		h.t.Helper()
		req := resource.ReadRequest{State: h.state(state)}
		resp := &resource.ReadResponse{State: req.State}
		h.r.Read(h.ctx, req, resp)
		if resp.Diagnostics.HasError() {
			h.t.Fatalf("Read: %v", resp.Diagnostics)
		}
		var got models.OrganizationSettingsResourceModel
		if diags := resp.State.Get(h.ctx, &got); diags.HasError() {
			h.t.Fatalf("decoding state: %v", diags)
		}
		return got
	}

	t.Run("API value replaces the state", func(t *testing.T) {
		h := newOrgSettingsHarness(t)
		h.expectGet(api.OrgResult{ID: orgSettingsTestOrgID, EnableCoreDumps: boolPtr(true), IsPCIEnabled: boolPtr(false)})

		got := run(h, orgStored(types.BoolValue(true), types.BoolValue(true)))

		requireBool(t, "pci_enabled", got.PCIEnabled, types.BoolValue(false))
	})

	t.Run("API omits the field: prior state is kept", func(t *testing.T) {
		h := newOrgSettingsHarness(t)
		h.expectGet(api.OrgResult{ID: orgSettingsTestOrgID, EnableCoreDumps: boolPtr(true)})

		got := run(h, orgStored(types.BoolValue(true), types.BoolValue(true)))

		requireBool(t, "pci_enabled", got.PCIEnabled, types.BoolValue(true))
	})
}
