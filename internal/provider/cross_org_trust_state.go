package provider

import (
	"context"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ resource.ResourceWithUpgradeState = &CrossOrgTrustResource{}

type legacyTrustState struct {
	ID             types.String `tfsdk:"id"`
	OrgID          types.String `tfsdk:"org_id"`
	TrustedOrgSlug types.String `tfsdk:"trusted_org_slug"`
	TrustedOrgID   types.String `tfsdk:"trusted_org_id"`
	AllowedScopes  types.List   `tfsdk:"allowed_scopes"`
	CreatedAt      types.String `tfsdk:"created_at"`
}

func (r *CrossOrgTrustResource) UpgradeState(_ context.Context) map[int64]resource.StateUpgrader {
	return map[int64]resource.StateUpgrader{0: {PriorSchema: &schema.Schema{Attributes: map[string]schema.Attribute{
		"id": schema.StringAttribute{Computed: true}, "org_id": schema.StringAttribute{Required: true}, "trusted_org_slug": schema.StringAttribute{Required: true}, "trusted_org_id": schema.StringAttribute{Computed: true}, "allowed_scopes": schema.ListAttribute{Optional: true, ElementType: types.StringType}, "created_at": schema.StringAttribute{Computed: true},
	}}, StateUpgrader: func(ctx context.Context, q resource.UpgradeStateRequest, p *resource.UpgradeStateResponse) {
		var old legacyTrustState
		p.Diagnostics.Append(q.State.Get(ctx, &old)...)
		if p.Diagnostics.HasError() {
			return
		}
		if old.OrgID.ValueString() == "" || old.ID.ValueString() == "" {
			p.Diagnostics.AddError("Cannot infer historical trust direction", "Import the retained record with verified source_org_id/trust_id. No direction is inferred from trusted_org_slug.")
			return
		}
		// Read resolves actual target, state and revision from source/id. Never infer
		// target from historical aliases, whose old descriptions were contradictory.
		m := crossOrgTrustModel{ID: old.ID, OrgID: old.OrgID, TrustedOrgSlug: old.TrustedOrgSlug, TrustedOrgID: old.TrustedOrgID, AllowedScopes: old.AllowedScopes, CreatedAt: old.CreatedAt, TargetOrgSlug: types.StringNull(), TargetOrgID: types.StringNull(), AllowedClientIDs: types.ListNull(types.StringType), MaxTokenTTL: types.Int64Null(), RequireMFA: types.BoolNull(), IsActive: types.BoolNull(), Revision: types.Int64Null()}
		p.Diagnostics.Append(p.State.Set(ctx, &m)...)
	}}}
}
