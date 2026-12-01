package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	frameworksdk "github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestIdentityProviderStateUpgradeDropsClientSecret(t *testing.T) {
	ctx := t.Context()
	r := &IdentityProviderResource{}
	old := r.UpgradeState(ctx)[0]
	var schema resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schema)
	prior := frameworksdk.State{Schema: *old.PriorSchema}
	resp := &resource.UpgradeStateResponse{State: frameworksdk.State{Schema: schema.Schema}}
	legacy := struct {
		ID                types.String `tfsdk:"id"`
		OrgID             types.String `tfsdk:"org_id"`
		Name              types.String `tfsdk:"name"`
		ProviderType      types.String `tfsdk:"provider_type"`
		ClientID          types.String `tfsdk:"client_id_attr"`
		ClientSecret      types.String `tfsdk:"client_secret"`
		AuthorizationURL  types.String `tfsdk:"authorization_url"`
		TokenURL          types.String `tfsdk:"token_url"`
		UserinfoURL       types.String `tfsdk:"userinfo_url"`
		Scopes            types.String `tfsdk:"scopes"`
		IsActive          types.Bool   `tfsdk:"is_active"`
		AllowJIT          types.Bool   `tfsdk:"allow_jit"`
		RolesClaim        types.String `tfsdk:"roles_claim"`
		RoleClaimMappings types.Map    `tfsdk:"role_claim_mappings"`
	}{
		ID: types.StringValue("idp-test"), OrgID: types.StringValue("org-test"),
		Name: types.StringValue("provider"), ProviderType: types.StringValue("oidc"),
		ClientID: types.StringValue("public-id"), ClientSecret: types.StringValue("owned-test-secret"),
		IsActive: types.BoolValue(true), AllowJIT: types.BoolValue(false),
		RoleClaimMappings: types.MapNull(types.StringType),
	}
	if diags := prior.Set(ctx, legacy); diags.HasError() {
		t.Fatal(diags)
	}
	old.StateUpgrader(ctx, resource.UpgradeStateRequest{State: &prior}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}
	var secret, id types.String
	if diags := resp.State.GetAttribute(ctx, path.Root("client_secret"), &secret); diags.HasError() || !secret.IsNull() {
		t.Fatalf("secret persisted in upgraded state; diagnostics: %v", diags)
	}
	if diags := resp.State.GetAttribute(ctx, path.Root("id"), &id); diags.HasError() || id.ValueString() != "idp-test" {
		t.Fatalf("registration id lost in upgrade; diagnostics: %v", diags)
	}
}
