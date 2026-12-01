package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"

	clavex "github.com/clavex-eu/clavex-sdk-go"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	frameworksdk "github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ resource.Resource = &FederationSubordinateResource{}
var _ resource.ResourceWithConfigure = &FederationSubordinateResource{}
var _ resource.ResourceWithImportState = &FederationSubordinateResource{}

// FederationSubordinateResource manages a clavex_federation_subordinate.
type FederationSubordinateResource struct{ client *clavex.Client }

func NewFederationSubordinateResource() resource.Resource {
	return &FederationSubordinateResource{}
}

type federationSubordinateModel struct {
	ID                       types.String `tfsdk:"id"`
	OrgID                    types.String `tfsdk:"org_id"`
	EntityID                 types.String `tfsdk:"entity_id"`
	Name                     types.String `tfsdk:"name"`
	EntityTypes              types.List   `tfsdk:"entity_types"`
	JWKS                     types.String `tfsdk:"jwks_json"`
	MetadataOverride         types.String `tfsdk:"metadata_override_json"`
	MetadataPolicy           types.String `tfsdk:"metadata_policy_json"`
	Constraints              types.String `tfsdk:"constraints_json"`
	JWKSURI                  types.String `tfsdk:"jwks_uri"`
	TrustMarkIDs             types.List   `tfsdk:"trust_mark_ids"`
	Status                   types.String `tfsdk:"status"`
	StatementLifetimeSeconds types.Int64  `tfsdk:"statement_lifetime_seconds"`
}

func (r *FederationSubordinateResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_federation_subordinate"
}

func (r *FederationSubordinateResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages an OpenID Federation subordinate entity registered under a Clavex trust anchor.",
		Attributes: map[string]schema.Attribute{
			"id":     schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"org_id": schema.StringAttribute{Required: true, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"entity_id": schema.StringAttribute{
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Description:   "Subordinate entity identifier URL (immutable natural key).",
			},
			"name":                       schema.StringAttribute{Required: true},
			"entity_types":               schema.ListAttribute{Required: true, ElementType: types.StringType, Description: "e.g. [\"openid_relying_party\"]."},
			"jwks_uri":                   schema.StringAttribute{Optional: true, Computed: true},
			"jwks_json":                  schema.StringAttribute{Optional: true, Computed: true, Description: "Public subordinate JWK Set."},
			"metadata_override_json":     schema.StringAttribute{Optional: true, Computed: true},
			"metadata_policy_json":       schema.StringAttribute{Optional: true, Computed: true},
			"constraints_json":           schema.StringAttribute{Optional: true, Computed: true},
			"trust_mark_ids":             schema.ListAttribute{Optional: true, Computed: true, ElementType: types.StringType},
			"status":                     schema.StringAttribute{Optional: true, Computed: true, Description: "active | suspended. Emergency revocation is an administrative operation."},
			"statement_lifetime_seconds": schema.Int64Attribute{Optional: true, Computed: true},
		},
	}
}

func (r *FederationSubordinateResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*clavex.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("Expected *clavex.Client, got %T", req.ProviderData))
		return
	}
	r.client = c
}

func (r *FederationSubordinateResource) params(ctx context.Context, plan *federationSubordinateModel) (clavex.RegisterSubordinateParams, error) {
	params := clavex.RegisterSubordinateParams{
		EntityID:                 plan.EntityID.ValueString(),
		Name:                     plan.Name.ValueString(),
		EntityTypes:              listToStrings(ctx, plan.EntityTypes),
		JWKSURI:                  plan.JWKSURI.ValueString(),
		TrustMarkIDs:             listToStrings(ctx, plan.TrustMarkIDs),
		Status:                   plan.Status.ValueString(),
		StatementLifetimeSeconds: int(plan.StatementLifetimeSeconds.ValueInt64()),
	}
	for _, doc := range []struct {
		name  string
		value types.String
		into  any
	}{
		{"jwks_json", plan.JWKS, &params.JWKS},
		{"metadata_override_json", plan.MetadataOverride, &params.MetadataOverride},
		{"metadata_policy_json", plan.MetadataPolicy, &params.MetadataPolicy},
		{"constraints_json", plan.Constraints, &params.Constraints},
	} {
		if doc.value.IsNull() || doc.value.IsUnknown() {
			continue
		}
		raw := json.RawMessage(doc.value.ValueString())
		var object map[string]json.RawMessage
		if !publicFederationValue(raw) || json.Unmarshal(raw, &object) != nil || json.Unmarshal(raw, doc.into) != nil {
			return params, fmt.Errorf("%s requires a public JSON object", doc.name)
		}
	}
	if params.Status == "revoked" {
		return params, errors.New("emergency revocation requires the administrative operation")
	}
	return params, nil
}

func (r *FederationSubordinateResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan federationSubordinateModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	params, err := r.params(ctx, &plan)
	if err != nil {
		resp.Diagnostics.AddError("Invalid subordinate configuration", err.Error())
		return
	}
	_, err = r.client.Federation.GetSubordinate(ctx, plan.OrgID.ValueString(), plan.EntityID.ValueString())
	if err == nil {
		resp.Diagnostics.AddError("Subordinate already registered", "Import the existing subordinate before managing it.")
		return
	}
	if !clavex.IsNotFound(err) {
		resp.Diagnostics.AddError("Cannot check subordinate", federationAPIError(err))
		return
	}
	sub, err := r.client.Federation.RegisterSubordinate(ctx, plan.OrgID.ValueString(), params)
	if err != nil {
		resp.Diagnostics.AddError("Error registering subordinate", federationAPIError(err))
		return
	}
	setSubordinateState(ctx, sub, &plan, &resp.State, &resp.Diagnostics)
}

func (r *FederationSubordinateResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state federationSubordinateModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !state.EntityID.IsNull() {
		sub, err := r.client.Federation.GetSubordinate(ctx, state.OrgID.ValueString(), state.EntityID.ValueString())
		if err == nil {
			if sub.ID != state.ID.ValueString() {
				resp.Diagnostics.AddError("Subordinate identity changed", "Import the current subordinate after reviewing the change.")
				return
			}
			setSubordinateState(ctx, sub, &state, &resp.State, &resp.Diagnostics)
			return
		}
		if !clavex.IsNotFound(err) {
			resp.Diagnostics.AddError("Error reading subordinate", federationAPIError(err))
			return
		}
	}
	subs, err := r.client.Federation.ListSubordinates(ctx, state.OrgID.ValueString(), "all")
	if err != nil {
		resp.Diagnostics.AddError("Error listing subordinates", federationAPIError(err))
		return
	}
	for i := range subs {
		if subs[i].ID == state.ID.ValueString() {
			setSubordinateState(ctx, &subs[i], &state, &resp.State, &resp.Diagnostics)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *FederationSubordinateResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state federationSubordinateModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	current, err := r.client.Federation.GetSubordinate(ctx, state.OrgID.ValueString(), state.EntityID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error checking subordinate", federationAPIError(err))
		return
	}
	observed := state
	if !flattenSubordinate(current, &observed) || !reflect.DeepEqual(state, observed) || current.Status == "revoked" {
		resp.Diagnostics.AddError("Subordinate changed or revoked", "Refresh and review the current registration before applying.")
		return
	}
	for _, pair := range []struct {
		desired  *types.String
		previous types.String
	}{
		{&plan.JWKS, state.JWKS}, {&plan.JWKSURI, state.JWKSURI}, {&plan.MetadataPolicy, state.MetadataPolicy},
		{&plan.MetadataOverride, state.MetadataOverride}, {&plan.Constraints, state.Constraints}, {&plan.Status, state.Status},
	} {
		if pair.desired.IsUnknown() {
			*pair.desired = pair.previous
		}
	}
	if plan.TrustMarkIDs.IsUnknown() {
		plan.TrustMarkIDs = state.TrustMarkIDs
	}
	if plan.StatementLifetimeSeconds.IsUnknown() {
		plan.StatementLifetimeSeconds = state.StatementLifetimeSeconds
	}
	params, err := r.params(ctx, &plan)
	if err != nil {
		resp.Diagnostics.AddError("Invalid subordinate configuration", err.Error())
		return
	}
	sub, err := r.client.Federation.UpdateSubordinate(ctx, plan.OrgID.ValueString(), plan.EntityID.ValueString(), params)
	if err != nil {
		resp.Diagnostics.AddError("Error updating subordinate", federationAPIError(err))
		return
	}
	setSubordinateState(ctx, sub, &plan, &resp.State, &resp.Diagnostics)
}

func (r *FederationSubordinateResource) Delete(_ context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	resp.Diagnostics.AddWarning("Subordinate registration retained", "Terraform detached this resource. Revocation remains a separate administrative action.")
}

func (r *FederationSubordinateResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts, err := splitID(req.ID, 2)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", "Format: <org_id>/<subordinate_id>")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, orgIDPath(), types.StringValue(parts[0]))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, idPath(), types.StringValue(parts[1]))...)
}

func setSubordinateState(ctx context.Context, sub *clavex.FederationSubordinate, model *federationSubordinateModel, state *frameworksdk.State, diagnostics *diag.Diagnostics) {
	if !flattenSubordinate(sub, model) {
		diagnostics.AddError("Unsafe subordinate response", "Expected public metadata, constraints, and key material.")
		return
	}
	diagnostics.Append(state.Set(ctx, model)...)
}

func flattenSubordinate(sub *clavex.FederationSubordinate, m *federationSubordinateModel) bool {
	m.ID = types.StringValue(sub.ID)
	m.EntityID = types.StringValue(sub.EntityID)
	m.Name = types.StringValue(sub.Name)
	m.EntityTypes = stringsToList(sub.EntityTypes)
	m.Status = types.StringValue(sub.Status)
	m.StatementLifetimeSeconds = types.Int64Value(int64(sub.StatementLifetimeSeconds))
	m.TrustMarkIDs = stringsToList(sub.TrustMarkIDs)
	if sub.JWKSURI == "" && !m.JWKSURI.Equal(types.StringValue("")) {
		m.JWKSURI = types.StringNull()
	} else {
		m.JWKSURI = types.StringValue(sub.JWKSURI)
	}
	for _, p := range []struct {
		attr *types.String
		raw  json.RawMessage
	}{
		{&m.JWKS, sub.JWKS}, {&m.MetadataOverride, sub.MetadataOverride},
		{&m.MetadataPolicy, sub.MetadataPolicy}, {&m.Constraints, sub.Constraints},
	} {
		if sameFederationJSON(p.raw, nil) {
			*p.attr = types.StringNull()
			continue
		}
		if !publicFederationValue(p.raw) {
			return false
		}
		if !sameFederationJSON(p.raw, json.RawMessage(p.attr.ValueString())) {
			*p.attr = types.StringValue(string(normalizeFederationJSON(p.raw)))
		}
	}
	return true
}
