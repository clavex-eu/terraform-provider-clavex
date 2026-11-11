package provider

import (
	"context"
	"fmt"
	clavex "github.com/clavex-eu/clavex-sdk-go"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ resource.Resource = &CrossOrgTrustResource{}
var _ resource.ResourceWithConfigure = &CrossOrgTrustResource{}
var _ resource.ResourceWithImportState = &CrossOrgTrustResource{}

// The trust is a directional legacy limit, not consent or delegation authority.
// Runtime tokens and G/H/D are never modelled in Terraform state.
type CrossOrgTrustResource struct{ client *clavex.Client }

func NewCrossOrgTrustResource() resource.Resource { return &CrossOrgTrustResource{} }

type crossOrgTrustModel struct {
	ID               types.String `tfsdk:"id"`
	OrgID            types.String `tfsdk:"org_id"`
	TargetOrgSlug    types.String `tfsdk:"target_org_slug"`
	TargetOrgID      types.String `tfsdk:"target_org_id"`
	TrustedOrgSlug   types.String `tfsdk:"trusted_org_slug"`
	TrustedOrgID     types.String `tfsdk:"trusted_org_id"`
	AllowedScopes    types.List   `tfsdk:"allowed_scopes"`
	AllowedClientIDs types.List   `tfsdk:"allowed_client_ids"`
	MaxTokenTTL      types.Int64  `tfsdk:"max_token_ttl"`
	RequireMFA       types.Bool   `tfsdk:"require_mfa"`
	IsActive         types.Bool   `tfsdk:"is_active"`
	Revision         types.Int64  `tfsdk:"revision"`
	CreatedAt        types.String `tfsdk:"created_at"`
}

func (r *CrossOrgTrustResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cross_org_trust"
}
func (r *CrossOrgTrustResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	stable := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = schema.Schema{Version: 1, Description: "Directional SOURCE org_id -> TARGET target_org_slug legacy trust. Updates use revision/If-Match and invalidate dependent delegation bindings. Reactivating the legacy relation never restores P/G/H. Import retained records instead of revoke/create. No runtime token or consent is stored.", Attributes: map[string]schema.Attribute{
		"id":                 schema.StringAttribute{Computed: true, PlanModifiers: stable},
		"org_id":             schema.StringAttribute{Required: true, Description: "SOURCE organization UUID. Never inferred from the target.", PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
		"target_org_slug":    schema.StringAttribute{Optional: true, Computed: true, Description: "Explicit TARGET slug. Required on create; resolved on import/read.", PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown(), stringplanmodifier.RequiresReplace()}},
		"target_org_id":      schema.StringAttribute{Computed: true, PlanModifiers: stable},
		"trusted_org_slug":   schema.StringAttribute{Optional: true, DeprecationMessage: "Ambiguous historical name: explicitly set target_org_slug. Direction is never inverted."},
		"trusted_org_id":     schema.StringAttribute{Computed: true, DeprecationMessage: "Use target_org_id.", PlanModifiers: stable},
		"allowed_scopes":     schema.ListAttribute{Optional: true, Computed: true, ElementType: types.StringType, PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()}, Description: "Additional legacy scope cap; empty means no additional cap, not a delegation grant."},
		"allowed_client_ids": schema.ListAttribute{Optional: true, Computed: true, ElementType: types.StringType, PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()}, Description: "Explicit target-owned allowed clients. An active trust requires a nonempty allowlist."},
		"max_token_ttl":      schema.Int64Attribute{Optional: true, Description: "Additional cap in seconds; null removes this cap."},
		"require_mfa":        schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}},
		"is_active":          schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}, Description: "Legacy relation state only; reactivation does not reactivate dependent bindings."},
		"revision":           schema.Int64Attribute{Computed: true, Description: "Server revision used for conditional update. A stale policy returns an error, never automatic retry."},
		"created_at":         schema.StringAttribute{Computed: true, PlanModifiers: stable},
	}}
}
func (r *CrossOrgTrustResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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
func trustTTL(v types.Int64) *int {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	n := int(v.ValueInt64())
	return &n
}
func (r *CrossOrgTrustResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var p crossOrgTrustModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &p)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if p.TargetOrgSlug.IsNull() || p.TargetOrgSlug.IsUnknown() || p.TargetOrgSlug.ValueString() == "" {
		resp.Diagnostics.AddError("Explicit target required", "Set target_org_slug; trusted_org_slug is not interpreted automatically.")
		return
	}
	if !p.TrustedOrgSlug.IsNull() && p.TrustedOrgSlug.ValueString() != p.TargetOrgSlug.ValueString() {
		resp.Diagnostics.AddError("Ambiguous direction", "Remove trusted_org_slug and explicitly confirm source org_id and target_org_slug.")
		return
	}
	active := true
	if !p.IsActive.IsNull() && !p.IsActive.IsUnknown() {
		active = p.IsActive.ValueBool()
	}
	clients := listToStrings(ctx, p.AllowedClientIDs)
	if active && len(clients) == 0 {
		resp.Diagnostics.AddError("Explicit allowlist required", "Set target-owned allowed_client_ids. No client is implicitly authorised.")
		return
	}
	t, e := r.client.CrossOrgTrust.Create(ctx, p.OrgID.ValueString(), clavex.CreateCrossOrgTrustParams{TargetOrgSlug: p.TargetOrgSlug.ValueString(), AllowedClientIDs: clients, AllowedScopes: listToStrings(ctx, p.AllowedScopes), MaxTokenTTL: trustTTL(p.MaxTokenTTL), RequireMFA: p.RequireMFA.ValueBool(), IsActive: &active})
	if e != nil {
		resp.Diagnostics.AddError("Error creating trust", e.Error())
		return
	}
	flattenCrossOrgTrust(t, &p)
	resp.Diagnostics.Append(resp.State.Set(ctx, &p)...)
}
func (r *CrossOrgTrustResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var p crossOrgTrustModel
	resp.Diagnostics.Append(req.State.Get(ctx, &p)...)
	if resp.Diagnostics.HasError() {
		return
	}
	t, e := r.client.CrossOrgTrust.Get(ctx, p.OrgID.ValueString(), p.ID.ValueString())
	if clavex.IsNotFound(e) {
		resp.State.RemoveResource(ctx)
		return
	}
	if e != nil {
		resp.Diagnostics.AddError("Error reading trust", e.Error())
		return
	}
	flattenCrossOrgTrust(t, &p)
	resp.Diagnostics.Append(resp.State.Set(ctx, &p)...)
}
func (r *CrossOrgTrustResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var p, old crossOrgTrustModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &p)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &old)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if p.TargetOrgSlug.ValueString() != old.TargetOrgSlug.ValueString() || p.OrgID.ValueString() != old.OrgID.ValueString() {
		resp.Diagnostics.AddError("Trust endpoints immutable", "Import an existing directional pair or explicitly create a new pair; no inversion/revoke-create update.")
		return
	}
	t, e := r.client.CrossOrgTrust.Update(ctx, old.OrgID.ValueString(), old.ID.ValueString(), old.Revision.ValueInt64(), clavex.UpdateCrossOrgTrustParams{AllowedScopes: listToStrings(ctx, p.AllowedScopes), AllowedClientIDs: listToStrings(ctx, p.AllowedClientIDs), MaxTokenTTL: trustTTL(p.MaxTokenTTL), RequireMFA: p.RequireMFA.ValueBool(), IsActive: p.IsActive.ValueBool()})
	if e != nil {
		resp.Diagnostics.AddError("Trust update rejected", e.Error()+"; refresh/review policy on revision conflict. Dependent bindings require new versions and approvals.")
		return
	}
	flattenCrossOrgTrust(t, &p)
	resp.Diagnostics.Append(resp.State.Set(ctx, &p)...)
}
func (r *CrossOrgTrustResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var p crossOrgTrustModel
	resp.Diagnostics.Append(req.State.Get(ctx, &p)...)
	if resp.Diagnostics.HasError() {
		return
	}
	t, e := r.client.CrossOrgTrust.Get(ctx, p.OrgID.ValueString(), p.ID.ValueString())
	if clavex.IsNotFound(e) {
		return
	}
	if e != nil {
		resp.Diagnostics.AddError("Error reading trust for revoke", e.Error())
		return
	}
	_, e = r.client.CrossOrgTrust.Update(ctx, p.OrgID.ValueString(), p.ID.ValueString(), p.Revision.ValueInt64(), clavex.UpdateCrossOrgTrustParams{AllowedScopes: t.AllowedScopes, AllowedClientIDs: t.AllowedClientIDs, MaxTokenTTL: t.MaxTokenTTL, RequireMFA: t.RequireMFA, IsActive: false})
	if e != nil {
		resp.Diagnostics.AddError("Revoke rejected", e.Error())
	}
}
func (r *CrossOrgTrustResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts, e := splitID(req.ID, 2)
	if e != nil {
		resp.Diagnostics.AddError("Invalid import ID", "Format: <source_org_id>/<trust_id>")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, orgIDPath(), types.StringValue(parts[0]))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, idPath(), types.StringValue(parts[1]))...)
}
func flattenCrossOrgTrust(t *clavex.CrossOrgTrust, m *crossOrgTrustModel) {
	m.ID = types.StringValue(t.ID)
	m.OrgID = types.StringValue(t.SourceOrgID)
	m.TargetOrgID = types.StringValue(t.TargetOrgID)
	m.TrustedOrgID = m.TargetOrgID
	if t.TargetOrgSlug != "" {
		m.TargetOrgSlug = types.StringValue(t.TargetOrgSlug)
	}
	m.AllowedScopes = stringsToList(t.AllowedScopes)
	m.AllowedClientIDs = stringsToList(t.AllowedClientIDs)
	m.MaxTokenTTL = types.Int64Null()
	if t.MaxTokenTTL != nil {
		m.MaxTokenTTL = types.Int64Value(int64(*t.MaxTokenTTL))
	}
	m.RequireMFA = types.BoolValue(t.RequireMFA)
	m.IsActive = types.BoolValue(t.IsActive)
	m.Revision = types.Int64Value(t.Revision)
	m.CreatedAt = types.StringValue(t.CreatedAt.Format("2006-01-02T15:04:05Z"))
}
