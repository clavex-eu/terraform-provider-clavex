package provider

import (
	"context"
	"errors"
	"fmt"
	"time"

	clavex "github.com/clavex-eu/clavex-sdk-go"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	frameworksdk "github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ resource.Resource = &IdentityProviderResource{}
var _ resource.ResourceWithConfigure = &IdentityProviderResource{}
var _ resource.ResourceWithImportState = &IdentityProviderResource{}
var _ resource.ResourceWithUpgradeState = &IdentityProviderResource{}

// IdentityProviderResource manages a clavex_identity_provider.
type IdentityProviderResource struct{ client *clavex.Client }

func NewIdentityProviderResource() resource.Resource { return &IdentityProviderResource{} }

type identityProviderModel struct {
	ID                  types.String `tfsdk:"id"`
	OrgID               types.String `tfsdk:"org_id"`
	Name                types.String `tfsdk:"name"`
	ProviderType        types.String `tfsdk:"provider_type"`
	ClientID            types.String `tfsdk:"client_id_attr"`
	ClientSecret        types.String `tfsdk:"client_secret"`
	ClientSecretVersion types.Int64  `tfsdk:"client_secret_version"`
	UpdatedAt           types.String `tfsdk:"updated_at"`
	EmailClaim          types.String `tfsdk:"email_claim"`
	FirstNameClaim      types.String `tfsdk:"first_name_claim"`
	LastNameClaim       types.String `tfsdk:"last_name_claim"`
	AuthorizationURL    types.String `tfsdk:"authorization_url"`
	TokenURL            types.String `tfsdk:"token_url"`
	UserinfoURL         types.String `tfsdk:"userinfo_url"`
	Scopes              types.String `tfsdk:"scopes"`
	IsActive            types.Bool   `tfsdk:"is_active"`
	AllowJIT            types.Bool   `tfsdk:"allow_jit"`
	RolesClaim          types.String `tfsdk:"roles_claim"`
	RoleClaimMappings   types.Map    `tfsdk:"role_claim_mappings"`
}

func (r *IdentityProviderResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_identity_provider"
}

func (r *IdentityProviderResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Version:     1,
		Description: "Manages an upstream OIDC/OAuth2 identity provider for SSO within a Clavex organisation.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"org_id": schema.StringAttribute{
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name":          schema.StringAttribute{Required: true},
			"provider_type": schema.StringAttribute{Required: true, Description: "An installed upstream OAuth/OIDC connector. Enterprise SAML uses clavex_federation_settings."},
			"client_id_attr": schema.StringAttribute{
				Required:    true,
				Description: "OAuth2 client_id for the upstream provider.",
			},
			"client_secret": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				WriteOnly:   true,
				Description: "Write-only upstream OAuth client secret. Increment client_secret_version for an intentional update.",
			},
			"client_secret_version": schema.Int64Attribute{Optional: true, Description: "Non-secret version marker for an intentional upstream secret update."},
			"updated_at":            schema.StringAttribute{Computed: true},
			"email_claim":           schema.StringAttribute{Optional: true, Computed: true},
			"first_name_claim":      schema.StringAttribute{Optional: true, Computed: true},
			"last_name_claim":       schema.StringAttribute{Optional: true, Computed: true},
			"authorization_url":     schema.StringAttribute{Optional: true, Computed: true},
			"token_url":             schema.StringAttribute{Optional: true, Computed: true},
			"userinfo_url":          schema.StringAttribute{Optional: true, Computed: true},
			"scopes":                schema.StringAttribute{Optional: true, Computed: true, Description: "Space-separated scopes (e.g. \"openid email profile\")."},
			"is_active":             schema.BoolAttribute{Optional: true, Computed: true, Description: "Defaults to active for new registrations. Omitted values preserve existing activation."},
			"allow_jit": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Automatically provision users on first login via this IdP.",
			},
			"roles_claim": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "JWT claim name that carries role assignments from the upstream IdP.",
			},
			"role_claim_mappings": schema.MapAttribute{
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				Description: "Maps upstream role values to Clavex role IDs.",
			},
		},
	}
}

func (r *IdentityProviderResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *IdentityProviderResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan identityProviderModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if plan.ProviderType.ValueString() == "apple" {
		resp.Diagnostics.AddError("Apple registration requires custody provisioning", "Configure the Apple signing credential through the existing admin workflow and import the registration.")
		return
	}
	var secret types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("client_secret"), &secret)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if secret.ValueString() == "" {
		resp.Diagnostics.AddError("Upstream client secret required", "Provide client_secret through the write-only input for a new registration.")
		return
	}
	params := identityProviderRegistration(ctx, plan)
	if plan.IsActive.IsUnknown() {
		params.IsActive = true
	}
	params.ClientSecret = secret.ValueString()
	idp, err := r.client.IdentityProviders.SaveRegistration(ctx, plan.OrgID.ValueString(), "", params)
	if err != nil {
		resp.Diagnostics.AddError("Error creating identity provider", identityRegistrationError(err))
		return
	}
	flattenIDP(idp, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *IdentityProviderResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state identityProviderModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	idp, err := r.client.IdentityProviders.GetRegistration(ctx, state.OrgID.ValueString(), state.ID.ValueString())
	if err != nil {
		if clavex.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading identity provider", identityRegistrationError(err))
		return
	}
	flattenIDP(idp, &state)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func identityProviderRegistration(ctx context.Context, m identityProviderModel) clavex.IdentityProviderRegistration {
	return clavex.IdentityProviderRegistration{
		Name: m.Name.ValueString(), ProviderType: m.ProviderType.ValueString(), ClientID: m.ClientID.ValueString(),
		AuthorizationURL: m.AuthorizationURL.ValueString(), TokenURL: m.TokenURL.ValueString(), UserinfoURL: m.UserinfoURL.ValueStringPointer(),
		Scopes: m.Scopes.ValueString(), EmailClaim: m.EmailClaim.ValueString(), FirstNameClaim: m.FirstNameClaim.ValueString(),
		LastNameClaim: m.LastNameClaim.ValueString(), IsActive: m.IsActive.ValueBool(), AllowJIT: m.AllowJIT.ValueBool(),
		RolesClaim: m.RolesClaim.ValueStringPointer(), RoleClaimMappings: mapToStrMap(ctx, m.RoleClaimMappings),
	}
}

func (r *IdentityProviderResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state identityProviderModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	current, err := r.client.IdentityProviders.GetRegistration(ctx, state.OrgID.ValueString(), state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error checking identity provider", identityRegistrationError(err))
		return
	}
	if state.UpdatedAt.ValueString() != current.UpdatedAt.Format(time.RFC3339Nano) || state.ProviderType != plan.ProviderType {
		resp.Diagnostics.AddError("Identity provider changed or connector differs", "Refresh and review the resource. A connector change requires a new registration.")
		return
	}
	for _, pair := range []struct {
		planned  *types.String
		previous types.String
	}{
		{&plan.AuthorizationURL, state.AuthorizationURL}, {&plan.TokenURL, state.TokenURL}, {&plan.UserinfoURL, state.UserinfoURL},
		{&plan.Scopes, state.Scopes}, {&plan.EmailClaim, state.EmailClaim}, {&plan.FirstNameClaim, state.FirstNameClaim},
		{&plan.LastNameClaim, state.LastNameClaim}, {&plan.RolesClaim, state.RolesClaim},
	} {
		if pair.planned.IsUnknown() {
			*pair.planned = pair.previous
		}
	}
	if plan.IsActive.IsUnknown() {
		plan.IsActive = state.IsActive
	}
	if plan.AllowJIT.IsUnknown() {
		plan.AllowJIT = state.AllowJIT
	}
	if plan.RoleClaimMappings.IsUnknown() {
		plan.RoleClaimMappings = state.RoleClaimMappings
	}
	params := identityProviderRegistration(ctx, plan)
	params.AppleTeamID, params.AppleKeyID = current.AppleTeamID, current.AppleKeyID
	if !plan.ClientSecretVersion.IsNull() && plan.ClientSecretVersion != state.ClientSecretVersion {
		var secret types.String
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("client_secret"), &secret)...)
		if resp.Diagnostics.HasError() {
			return
		}
		if secret.ValueString() == "" {
			resp.Diagnostics.AddError("Upstream client secret required", "A changed client_secret_version requires the write-only client_secret.")
			return
		}
		params.ClientSecret = secret.ValueString()
	}
	idp, err := r.client.IdentityProviders.SaveRegistration(ctx, state.OrgID.ValueString(), state.ID.ValueString(), params)
	if err != nil {
		resp.Diagnostics.AddError("Error updating identity provider", identityRegistrationError(err))
		return
	}
	flattenIDP(idp, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *IdentityProviderResource) Delete(_ context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	resp.Diagnostics.AddWarning("Identity provider retained", "Terraform detached this provider. Admin disablement and deletion remain separate authorized operations.")
}

func (r *IdentityProviderResource) UpgradeState(ctx context.Context) map[int64]resource.StateUpgrader {
	var current resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &current)
	prior := current.Schema
	prior.Version = 0
	for _, field := range []string{"client_secret_version", "updated_at", "email_claim", "first_name_claim", "last_name_claim"} {
		delete(prior.Attributes, field)
	}
	prior.Attributes["client_secret"] = schema.StringAttribute{Optional: true, Sensitive: true}
	return map[int64]resource.StateUpgrader{0: {
		PriorSchema: &prior,
		StateUpgrader: func(ctx context.Context, req resource.UpgradeStateRequest, resp *resource.UpgradeStateResponse) {
			upgradeIdentityProviderState(ctx, req.State, &resp.State, resp)
		},
	}}
}

func upgradeIdentityProviderState(ctx context.Context, prior *frameworksdk.State, state *frameworksdk.State, resp *resource.UpgradeStateResponse) {
	resp.Diagnostics.Append(state.Set(ctx, identityProviderModel{RoleClaimMappings: types.MapNull(types.StringType)})...)
	if resp.Diagnostics.HasError() {
		return
	}
	for _, field := range []string{"id", "org_id", "name", "provider_type", "client_id_attr", "authorization_url", "token_url", "userinfo_url", "scopes", "is_active", "allow_jit", "roles_claim", "role_claim_mappings"} {
		p := path.Root(field)
		var v attr.Value
		resp.Diagnostics.Append(prior.GetAttribute(ctx, p, &v)...)
		if !resp.Diagnostics.HasError() {
			resp.Diagnostics.Append(state.SetAttribute(ctx, p, v)...)
		}
	}
}

func (r *IdentityProviderResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts, err := splitID(req.ID, 2)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", "Format: <org_id>/<idp_id>")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, orgIDPath(), types.StringValue(parts[0]))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, idPath(), types.StringValue(parts[1]))...)
}

func flattenIDP(idp *clavex.IdentityProvider, m *identityProviderModel) {
	m.ClientSecret = types.StringNull()
	m.UpdatedAt = types.StringValue(idp.UpdatedAt.Format(time.RFC3339Nano))
	m.EmailClaim = types.StringValue(idp.EmailClaim)
	m.FirstNameClaim = types.StringValue(idp.FirstNameClaim)
	m.LastNameClaim = types.StringValue(idp.LastNameClaim)
	m.ID = types.StringValue(idp.ID)
	m.OrgID = types.StringValue(idp.OrgID)
	m.Name = types.StringValue(idp.Name)
	m.ProviderType = types.StringValue(idp.ProviderType)
	m.ClientID = types.StringValue(idp.ClientID)
	m.AuthorizationURL = types.StringValue(idp.AuthorizationURL)
	m.TokenURL = types.StringValue(idp.TokenURL)
	m.UserinfoURL = ptrToStrAttr(idp.UserinfoURL)
	m.Scopes = types.StringValue(idp.Scopes)
	m.IsActive = types.BoolValue(idp.IsActive)
	m.AllowJIT = types.BoolValue(idp.AllowJIT)
	m.RolesClaim = ptrToStrAttr(idp.RolesClaim)
	m.RoleClaimMappings = strMapToMap(idp.RoleClaimMappings)
}

func identityRegistrationError(err error) string {
	var api *clavex.APIError
	if errors.As(err, &api) {
		return fmt.Sprintf("Clavex Admin API returned HTTP %d.", api.StatusCode)
	}
	return "Clavex Admin API request did not complete."
}
