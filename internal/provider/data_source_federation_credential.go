package provider

import (
	"context"

	clavex "github.com/clavex-eu/clavex-sdk-go"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type federationCredentialDataSource struct{ client *clavex.Client }

func NewFederationCredentialDataSource() datasource.DataSource {
	return &federationCredentialDataSource{}
}

type federationCredentialData struct {
	ID          types.String `tfsdk:"id"`
	OrgID       types.String `tfsdk:"org_id"`
	Credential  types.String `tfsdk:"credential_id"`
	Purpose     types.String `tfsdk:"purpose"`
	State       types.String `tfsdk:"state"`
	Fingerprint types.String `tfsdk:"certificate_sha256"`
	NotBefore   types.String `tfsdk:"not_before"`
	NotAfter    types.String `tfsdk:"not_after"`
}

func (d *federationCredentialDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_federation_credential"
}

func (d *federationCredentialDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Looks up the opaque reference and public certificate fingerprint of an existing federation credential.",
		Attributes: map[string]schema.Attribute{
			"id":                 schema.StringAttribute{Computed: true},
			"org_id":             schema.StringAttribute{Optional: true, Description: "Omit for the superadmin-owned credential store."},
			"credential_id":      schema.StringAttribute{Required: true},
			"purpose":            schema.StringAttribute{Required: true},
			"state":              schema.StringAttribute{Computed: true},
			"certificate_sha256": schema.StringAttribute{Computed: true},
			"not_before":         schema.StringAttribute{Computed: true},
			"not_after":          schema.StringAttribute{Computed: true},
		},
	}
}

func (d *federationCredentialDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*clavex.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", "Credential lookup requires the Clavex SDK client.")
		return
	}
	d.client = client
}

func (d *federationCredentialDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state federationCredentialData
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !state.OrgID.IsNull() && state.OrgID.ValueString() == "" {
		resp.Diagnostics.AddError("Invalid credential owner", "Pass a tenant ID or omit org_id for the platform scope.")
		return
	}
	keys, err := d.client.Federation.CredentialReferences(ctx, state.OrgID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Cannot read credential references", federationAPIError(err))
		return
	}
	for _, key := range keys {
		if key.ID != state.Credential.ValueString() || key.Purpose != state.Purpose.ValueString() {
			continue
		}
		if key.OrgID == nil && !state.OrgID.IsNull() ||
			key.OrgID != nil && (state.OrgID.IsNull() || *key.OrgID != state.OrgID.ValueString()) {
			continue
		}
		state.ID = types.StringValue(key.ID)
		state.State = types.StringValue(key.State)
		state.Fingerprint = types.StringValue(key.Fingerprint)
		state.NotBefore = types.StringValue(key.NotBefore)
		state.NotAfter = types.StringValue(key.NotAfter)
		resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
		return
	}
	resp.Diagnostics.AddError("Credential not found", "Check the existing credential identifier, purpose, and owner.")
}
