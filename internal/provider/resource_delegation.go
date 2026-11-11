package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"strings"

	clavex "github.com/clavex-eu/clavex-sdk-go"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// These resources contain configuration/approval metadata only. G/H/D and all
// runtime credentials deliberately have no Terraform resource or state field.
type DelegationBindingResource struct{ client *clavex.Client }

func NewDelegationBindingResource() resource.Resource { return &DelegationBindingResource{} }

type delegationBindingModel struct {
	ID      types.String `tfsdk:"id"`
	OrgID   types.String `tfsdk:"org_id"`
	TrustID types.String `tfsdk:"trust_id"`
	Spec    types.String `tfsdk:"spec_json"`
	Version types.Int64  `tfsdk:"version"`
	Revoked types.Bool   `tfsdk:"revoked"`
}

func (r *DelegationBindingResource) Metadata(_ context.Context, q resource.MetadataRequest, p *resource.MetadataResponse) {
	p.TypeName = q.ProviderTypeName + "_delegation_binding"
}
func (r *DelegationBindingResource) Schema(_ context.Context, _ resource.SchemaRequest, p *resource.SchemaResponse) {
	p.Schema = schema.Schema{Description: "SOURCE-admin owned P configuration. Updates produce a new version and clear both approvals. No consent or runtime authority is created. Reactivation requires an explicit spec/reactivate_relation and bilateral approval.", Attributes: map[string]schema.Attribute{
		"id":        schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
		"org_id":    schema.StringAttribute{Required: true, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
		"trust_id":  schema.StringAttribute{Required: true, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
		"spec_json": schema.StringAttribute{Required: true, Description: "DelegationSpec configuration JSON only. fresh_parent/user_consent. Runtime tokens, grants and secrets are rejected by strict decoding."},
		"version":   schema.Int64Attribute{Computed: true},
		"revoked":   schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}, Description: "Explicit withdrawal. Setting false requires a new version and approvals; never restores old G/H."},
	}}
}
func (r *DelegationBindingResource) Configure(_ context.Context, q resource.ConfigureRequest, p *resource.ConfigureResponse) {
	if q.ProviderData == nil {
		return
	}
	var ok bool
	r.client, ok = q.ProviderData.(*clavex.Client)
	if !ok {
		p.Diagnostics.AddError("Unexpected provider data", "Expected Clavex client")
	}
}
func decodeDelegationSpec(raw string) (clavex.DelegationSpec, error) {
	var s clavex.DelegationSpec
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	if e := d.Decode(&s); e != nil {
		return s, e
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return s, fmt.Errorf("single JSON policy required")
	}
	if s.AuthorityMode != "fresh_parent" || s.AuthorizationBasis != "user_consent" {
		return s, fmt.Errorf("only fresh_parent/user_consent implemented")
	}
	return s, nil
}
func flattenDelegationBinding(b *clavex.DelegationBinding, p *delegationBindingModel) {
	p.ID = types.StringValue(b.ID)
	p.OrgID = types.StringValue(b.SourceOrg)
	p.TrustID = types.StringValue(b.TrustID)
	p.Version = types.Int64Value(int64(b.Version))
	p.Revoked = types.BoolValue(b.Revoked)
	old, e := decodeDelegationSpec(p.Spec.ValueString())
	if e == nil && reflect.DeepEqual(old, b.Spec) {
		return
	}
	data, _ := json.Marshal(b.Spec)
	p.Spec = types.StringValue(string(data))
}
func (r *DelegationBindingResource) Create(ctx context.Context, q resource.CreateRequest, p *resource.CreateResponse) {
	var m delegationBindingModel
	p.Diagnostics.Append(q.Plan.Get(ctx, &m)...)
	if p.Diagnostics.HasError() {
		return
	}
	s, e := decodeDelegationSpec(m.Spec.ValueString())
	if e != nil {
		p.Diagnostics.AddError("Invalid binding policy", e.Error())
		return
	}
	if m.Revoked.ValueBool() {
		p.Diagnostics.AddError("Inactive create unsupported", "Propose a non-authoritative unapproved version, then revoke if needed.")
		return
	}
	b, e := r.client.Delegation.Propose(ctx, m.OrgID.ValueString(), m.TrustID.ValueString(), s)
	if e != nil {
		p.Diagnostics.AddError("Propose failed", e.Error())
		return
	}
	flattenDelegationBinding(b, &m)
	p.Diagnostics.Append(p.State.Set(ctx, &m)...)
}
func (r *DelegationBindingResource) Read(ctx context.Context, q resource.ReadRequest, p *resource.ReadResponse) {
	var m delegationBindingModel
	p.Diagnostics.Append(q.State.Get(ctx, &m)...)
	if p.Diagnostics.HasError() {
		return
	}
	b, e := r.client.Delegation.Get(ctx, m.OrgID.ValueString(), m.ID.ValueString())
	if clavex.IsNotFound(e) {
		p.State.RemoveResource(ctx)
		return
	}
	if e != nil {
		p.Diagnostics.AddError("Read failed", e.Error())
		return
	}
	flattenDelegationBinding(b, &m)
	p.Diagnostics.Append(p.State.Set(ctx, &m)...)
}
func (r *DelegationBindingResource) Update(ctx context.Context, q resource.UpdateRequest, p *resource.UpdateResponse) {
	var m, old delegationBindingModel
	p.Diagnostics.Append(q.Plan.Get(ctx, &m)...)
	p.Diagnostics.Append(q.State.Get(ctx, &old)...)
	if p.Diagnostics.HasError() {
		return
	}
	s, e := decodeDelegationSpec(m.Spec.ValueString())
	if e != nil {
		p.Diagnostics.AddError("Invalid binding policy", e.Error())
		return
	}
	action := "update"
	var spec *clavex.DelegationSpec = &s
	if m.Revoked.ValueBool() {
		action = "revoke"
		spec = nil
		if m.Spec.ValueString() != old.Spec.ValueString() {
			p.Diagnostics.AddError("Separate policy and revocation", "Revoke the current version before proposing changed policy in a separate operation.")
			return
		}
	} else if s.ReactivateRelation {
		action = "reactivate"
	}
	b, e := r.client.Delegation.Change(ctx, old.OrgID.ValueString(), old.ID.ValueString(), int(old.Version.ValueInt64()), action, spec)
	if e != nil {
		p.Diagnostics.AddError("Conditional change rejected", e.Error())
		return
	}
	flattenDelegationBinding(b, &m)
	p.Diagnostics.Append(p.State.Set(ctx, &m)...)
}
func (r *DelegationBindingResource) Delete(ctx context.Context, q resource.DeleteRequest, p *resource.DeleteResponse) {
	var m delegationBindingModel
	p.Diagnostics.Append(q.State.Get(ctx, &m)...)
	if p.Diagnostics.HasError() {
		return
	}
	_, e := r.client.Delegation.Change(ctx, m.OrgID.ValueString(), m.ID.ValueString(), int(m.Version.ValueInt64()), "revoke", nil)
	if e != nil {
		p.Diagnostics.AddError("Revoke failed", e.Error())
	}
}
func (r *DelegationBindingResource) ImportState(ctx context.Context, q resource.ImportStateRequest, p *resource.ImportStateResponse) {
	v, e := splitID(q.ID, 2)
	if e != nil {
		p.Diagnostics.AddError("Invalid ID", "Use source_org_id/binding_id")
		return
	}
	p.Diagnostics.Append(p.State.SetAttribute(ctx, path.Root("org_id"), v[0])...)
	p.Diagnostics.Append(p.State.SetAttribute(ctx, path.Root("id"), v[1])...)
}

// A separate resource per tenant/provider alias prevents A from approving B.
// Approval withdrawal revokes P bilaterally; it never silently removes just one
// approval while leaving already issued proofs authorised.
type DelegationApprovalResource struct{ client *clavex.Client }

func NewDelegationApprovalResource() resource.Resource { return &DelegationApprovalResource{} }

type delegationApprovalModel struct {
	ID        types.String `tfsdk:"id"`
	OrgID     types.String `tfsdk:"org_id"`
	BindingID types.String `tfsdk:"binding_id"`
	Version   types.Int64  `tfsdk:"version"`
}

func (r *DelegationApprovalResource) Metadata(_ context.Context, q resource.MetadataRequest, p *resource.MetadataResponse) {
	p.TypeName = q.ProviderTypeName + "_delegation_approval"
}
func (r *DelegationApprovalResource) Schema(_ context.Context, _ resource.SchemaRequest, p *resource.SchemaResponse) {
	p.Schema = schema.Schema{Description: "One tenant's approval of an EXACT P version. Use distinct source/target provider identities. Deleting withdraws the binding; other approvals are not restored automatically.", Attributes: map[string]schema.Attribute{
		"id": schema.StringAttribute{Computed: true}, "org_id": schema.StringAttribute{Required: true, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}}, "binding_id": schema.StringAttribute{Required: true, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}}, "version": schema.Int64Attribute{Required: true}}}
}
func (r *DelegationApprovalResource) Configure(_ context.Context, q resource.ConfigureRequest, p *resource.ConfigureResponse) {
	if q.ProviderData == nil {
		return
	}
	var ok bool
	r.client, ok = q.ProviderData.(*clavex.Client)
	if !ok {
		p.Diagnostics.AddError("Unexpected provider data", "Expected Clavex client")
	}
}
func (r *DelegationApprovalResource) approve(ctx context.Context, m *delegationApprovalModel) error {
	_, e := r.client.Delegation.Change(ctx, m.OrgID.ValueString(), m.BindingID.ValueString(), int(m.Version.ValueInt64()), "approve", nil)
	if e == nil {
		m.ID = types.StringValue(m.OrgID.ValueString() + "/" + m.BindingID.ValueString())
	}
	return e
}
func (r *DelegationApprovalResource) Create(ctx context.Context, q resource.CreateRequest, p *resource.CreateResponse) {
	var m delegationApprovalModel
	p.Diagnostics.Append(q.Plan.Get(ctx, &m)...)
	if p.Diagnostics.HasError() {
		return
	}
	if e := r.approve(ctx, &m); e != nil {
		p.Diagnostics.AddError("Approval rejected", e.Error())
		return
	}
	p.Diagnostics.Append(p.State.Set(ctx, &m)...)
}
func (r *DelegationApprovalResource) Update(ctx context.Context, q resource.UpdateRequest, p *resource.UpdateResponse) {
	var m delegationApprovalModel
	p.Diagnostics.Append(q.Plan.Get(ctx, &m)...)
	if p.Diagnostics.HasError() {
		return
	}
	if e := r.approve(ctx, &m); e != nil {
		p.Diagnostics.AddError("Approval rejected", e.Error())
		return
	}
	p.Diagnostics.Append(p.State.Set(ctx, &m)...)
}
func (r *DelegationApprovalResource) Read(ctx context.Context, q resource.ReadRequest, p *resource.ReadResponse) {
	var m delegationApprovalModel
	p.Diagnostics.Append(q.State.Get(ctx, &m)...)
	if p.Diagnostics.HasError() {
		return
	}
	b, e := r.client.Delegation.Get(ctx, m.OrgID.ValueString(), m.BindingID.ValueString())
	if e != nil {
		p.Diagnostics.AddError("Read failed", e.Error())
		return
	}
	own := b.SourceOrg == m.OrgID.ValueString() && b.ApprovedA || b.TargetOrg == m.OrgID.ValueString() && b.ApprovedB
	if b.Revoked || b.Version != int(m.Version.ValueInt64()) || !own {
		p.State.RemoveResource(ctx)
		return
	}
	p.Diagnostics.Append(p.State.Set(ctx, &m)...)
}
func (r *DelegationApprovalResource) Delete(ctx context.Context, q resource.DeleteRequest, p *resource.DeleteResponse) {
	var m delegationApprovalModel
	p.Diagnostics.Append(q.State.Get(ctx, &m)...)
	if p.Diagnostics.HasError() {
		return
	}
	b, e := r.client.Delegation.Get(ctx, m.OrgID.ValueString(), m.BindingID.ValueString())
	if e != nil {
		p.Diagnostics.AddError("Read failed", e.Error())
		return
	}
	if b.Version != int(m.Version.ValueInt64()) {
		return
	}
	_, e = r.client.Delegation.Change(ctx, m.OrgID.ValueString(), m.BindingID.ValueString(), b.Version, "revoke", nil)
	if e != nil {
		p.Diagnostics.AddError("Withdraw rejected", e.Error())
	}
}
