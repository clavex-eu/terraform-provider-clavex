package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	clavex "github.com/clavex-eu/clavex-sdk-go"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const authorityFields = "enabled trust_anchor_mode trust_anchor_entity_id organization_name contacts homepage_uri logo_uri statement_lifetime_seconds authority_hints anchors automatic_registration explicit_registration required_rp_trust_marks required_op_trust_marks signing_credential_id"

type federationSettingsSpec struct {
	fields    string
	immutable string
	existing  bool
}

var federationSettingsKinds = map[clavex.FederationConfigKind]federationSettingsSpec{
	clavex.FederationPlatform:       {fields: authorityFields, existing: true},
	clavex.FederationTenant:         {fields: authorityFields + " shared_anchors resolve_subjects historical_keys wallet_federation"},
	clavex.FederationEnterpriseSAML: {fields: "client_id enabled name issuer metadata_url metadata_sha256 signing_ref encryption_ref authn_context require_encryption identity_policy self_service_linking attribute_mappings", immutable: "client_id"},
	clavex.FederationSwedenConnect:  {fields: "enabled version entity_id acs issuer metadata_source trust_pin signing_ref encryption_ref authn_context identity_policy self_service_linking sector entity_categories want_assertions_signed ui", immutable: "version entity_id acs signing_ref encryption_ref", existing: true},
	clavex.FederationBrokerPolicy:   {fields: "policy issuer public_key_pem algorithm required_acr map_roles self_service_linking verified_attribute_matching federation"},
	clavex.FederationSPIDPolicy:     {fields: "policy self_service_linking verified_attribute_matching"},
	clavex.FederationBundIDPolicy:   {fields: "policy issuer idp_signing_sha256 self_service_linking"},
	clavex.FederationEidasPolicy:    {fields: "policy issuer self_service_linking"},
	clavex.FederationSPID:           {fields: "authn_level attribute_set is_active"},
	clavex.FederationSPIDPlatform:   {fields: "entity_id org_name org_display_name org_locality org_url contact_email contact_phone entity_type", immutable: "entity_id entity_type", existing: true},
	clavex.FederationBundIDSAML:     {fields: "entity_id org_name org_display_name org_url contact_email contact_phone environment min_loa attribute_set is_active", immutable: "entity_id environment", existing: true},
	clavex.FederationEidas:          {fields: "entity_id eidas_node_url acs_url requested_loa org_name org_display_name org_url contact_email is_active", immutable: "entity_id acs_url", existing: true},
}

const swedenRuntimeFields = "signing_sha256 encryption_sha256 previous_signing_ref previous_signing_sha256 previous_signing_retire_at previous_encryption_ref previous_encryption_retire_at next_signing_ref next_encryption_ref"

type FederationSettingsResource struct{ client *clavex.Client }

var (
	_ resource.ResourceWithConfigure   = (*FederationSettingsResource)(nil)
	_ resource.ResourceWithImportState = (*FederationSettingsResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*FederationSettingsResource)(nil)
)

func NewFederationSettingsResource() resource.Resource { return &FederationSettingsResource{} }

type federationSettingsModel struct {
	ID               types.String `tfsdk:"id"`
	Kind             types.String `tfsdk:"kind"`
	OrgID            types.String `tfsdk:"org_id"`
	RegistrationID   types.String `tfsdk:"registration_id"`
	Settings         types.String `tfsdk:"settings_json"`
	Revision         types.Int64  `tfsdk:"revision"`
	PlatformRevision types.Int64  `tfsdk:"platform_revision"`
	Modified         types.String `tfsdk:"updated_at"`
}

func (r *FederationSettingsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_federation_settings"
}

func (r *FederationSettingsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages public federation configuration through its existing administrative authority. Destroy detaches Terraform without changing the remote configuration.",
		Attributes: map[string]schema.Attribute{
			"id":                schema.StringAttribute{Computed: true},
			"kind":              schema.StringAttribute{Required: true},
			"org_id":            schema.StringAttribute{Optional: true},
			"registration_id":   schema.StringAttribute{Optional: true, Description: "Upstream OAuth/OIDC registration ID, for broker_identity_policy only."},
			"settings_json":     schema.StringAttribute{Required: true, Description: "JSON object of explicitly managed public fields. Omitted fields stay under existing administration."},
			"revision":          schema.Int64Attribute{Computed: true},
			"platform_revision": schema.Int64Attribute{Computed: true},
			"updated_at":        schema.StringAttribute{Computed: true},
		},
	}
}

func (r *FederationSettingsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*clavex.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", "Federation requires the Clavex SDK client.")
		return
	}
	r.client = client
}

func (m federationSettingsModel) ref() (clavex.FederationConfigRef, federationSettingsSpec, error) {
	kind := clavex.FederationConfigKind(m.Kind.ValueString())
	ref := clavex.FederationConfigRef{Kind: kind, OrgID: m.OrgID.ValueString(), ProviderID: m.RegistrationID.ValueString()}
	spec, ok := federationSettingsKinds[kind]
	if !ok || (!m.OrgID.IsNull() && ref.OrgID == "") || (kind == clavex.FederationPlatform || kind == clavex.FederationSPIDPlatform) != (ref.OrgID == "") ||
		(kind == clavex.FederationBrokerPolicy) != (ref.ProviderID != "") {
		return ref, spec, fmt.Errorf("use a supported kind, an organization ID except for platform and spid_platform, and a registration ID only for broker_identity_policy")
	}
	if kind == clavex.FederationEnterpriseSAML {
		ref.ProviderID = m.ID.ValueString()
	}
	return ref, spec, nil
}

func federationDocument(raw string, spec federationSettingsSpec) (clavex.FederationConfiguration, error) {
	var doc clavex.FederationConfiguration
	if json.Unmarshal([]byte(raw), &doc) != nil || len(doc) == 0 {
		return nil, fmt.Errorf("settings_json must be a nonempty JSON object")
	}
	allowed := strings.Fields(spec.fields)
	for name, value := range doc {
		if !slices.Contains(allowed, name) {
			return nil, fmt.Errorf("unknown administrative settings field %q", name)
		}
		if !publicFederationValue(value) {
			return nil, fmt.Errorf("field %q may contain only public configuration or opaque credential references", name)
		}
	}
	return doc, nil
}

func publicFederationValue(raw json.RawMessage) bool {
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return false
	}
	var public func(any) bool
	public = func(v any) bool {
		switch v := v.(type) {
		case string:
			s := strings.ToUpper(v)
			return !strings.Contains(s, "PRIVATE KEY-----") && !strings.Contains(s, "<SAML:ASSERTION") &&
				!strings.Contains(s, "<SAML2:ASSERTION") && !strings.HasPrefix(s, "BEARER ") && !strings.HasPrefix(s, "EYJ")
		case []any:
			for _, item := range v {
				if !public(item) {
					return false
				}
			}
		case map[string]any:
			for key, item := range v {
				switch strings.ToLower(key) {
				case "private_key", "private_key_pem", "client_secret", "password", "secret", "access_token", "refresh_token",
					"id_token", "token", "assertion", "attestation", "external_subject", "name_id", "nameid",
					"personal_identity_number", "personalidentitynumber", "fiscal_number":
					return false
				case "d", "p", "q", "dp", "dq", "qi", "oth", "k":
					if _, jwk := v["kty"]; jwk {
						return false
					}
				}
				if !public(item) {
					return false
				}
			}
		}
		return true
	}
	return public(value)
}

func sameFederationJSON(a, b json.RawMessage) bool {
	if len(a) == 0 {
		a = json.RawMessage("null")
	}
	if len(b) == 0 {
		b = json.RawMessage("null")
	}
	left, right := normalizeFederationJSON(a), normalizeFederationJSON(b)
	return left != nil && right != nil && bytes.Equal(left, right)
}

func (r *FederationSettingsResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var plan, state federationSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if plan.Kind.IsUnknown() || plan.OrgID.IsUnknown() || plan.RegistrationID.IsUnknown() {
		return
	}
	if !req.State.Raw.IsNull() {
		resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
		if plan.Kind != state.Kind || plan.OrgID != state.OrgID || plan.RegistrationID != state.RegistrationID {
			resp.Diagnostics.AddError("Federation scope is immutable", "Use a separate resource address for a different federation scope.")
			return
		}
	}
	if plan.Settings.IsUnknown() {
		return
	}
	_, spec, err := plan.ref()
	if err == nil {
		_, err = federationDocument(plan.Settings.ValueString(), spec)
	}
	if err != nil {
		resp.Diagnostics.AddError("Invalid federation configuration", err.Error())
	}
}

func (r *FederationSettingsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state federationSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ref, spec, err := state.ref()
	if err != nil {
		resp.Diagnostics.AddError("Invalid federation scope", err.Error())
		return
	}
	current, err := r.client.Federation.GetConfiguration(ctx, ref)
	if err != nil {
		if clavex.IsNotFound(err) && !state.Settings.IsNull() {
			resp.State.RemoveResource(ctx)
		} else {
			resp.Diagnostics.AddError("Cannot read federation settings", federationAPIError(err))
		}
		return
	}
	if !current.Active || current.Settings == nil || (isRevisionedSettings(ref.Kind) && current.Revision == 0) {
		resp.Diagnostics.AddError("Federation configuration unavailable", "Import requires an active administrative authority and existing configuration.")
		return
	}
	if err := setFederationState(&state, current, spec); err != nil {
		resp.Diagnostics.AddError("Unsafe federation response", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *FederationSettingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan federationSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if !resp.Diagnostics.HasError() {
		if err := r.apply(ctx, &plan, nil); err != nil {
			resp.Diagnostics.AddError("Cannot create federation settings", err.Error())
			return
		}
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
}

func (r *FederationSettingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state federationSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if !resp.Diagnostics.HasError() {
		plan.ID = state.ID
		if err := r.apply(ctx, &plan, &state); err != nil {
			resp.Diagnostics.AddError("Cannot update federation settings", err.Error())
			return
		}
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
}

func (r *FederationSettingsResource) apply(ctx context.Context, plan, prior *federationSettingsModel) error {
	ref, spec, err := plan.ref()
	if err != nil {
		return err
	}
	desired, err := federationDocument(plan.Settings.ValueString(), spec)
	if err != nil {
		return err
	}
	if prior == nil && spec.existing {
		return fmt.Errorf("import this existing federation resource before managing it")
	}
	current := &clavex.FederationConfigSnapshot{Active: true}
	if ref.Kind != clavex.FederationEnterpriseSAML || prior != nil {
		current, err = r.client.Federation.GetConfiguration(ctx, ref)
		if prior == nil && ref.Kind == clavex.FederationSPID && clavex.IsNotFound(err) {
			current, err = &clavex.FederationConfigSnapshot{Active: true}, nil
		}
		if err != nil {
			return errors.New(federationAPIError(err))
		}
	}
	if !current.Active {
		return fmt.Errorf("the Admin API authority must be activated outside Terraform")
	}
	if prior != nil {
		if current.Revision != prior.Revision.ValueInt64() || current.PlatformRevision != prior.PlatformRevision.ValueInt64() || current.Modified != prior.Modified.ValueString() {
			return fmt.Errorf("federation revision changed after planning; refresh and review a new plan")
		}
		var previous clavex.FederationConfiguration
		if json.Unmarshal([]byte(prior.Settings.ValueString()), &previous) != nil || !sameFederationJSON(federationJSON(previous), federationJSON(projectFederationSettings(current, spec, previous))) {
			return fmt.Errorf("settings changed after planning; refresh and review a new plan")
		}
	} else if current.Revision > 0 || ref.Kind == clavex.FederationSPID && current.Settings != nil {
		return fmt.Errorf("configuration already exists; import it before managing it")
	}
	// Merge only public fields accepted by the endpoint. Sweden Connect rotation
	// fields stay with their existing custody authority.
	wireSpec := spec
	if ref.Kind == clavex.FederationSwedenConnect {
		wireSpec.fields += " " + swedenRuntimeFields
	}
	wire := projectFederationSettings(current, wireSpec, nil)
	if ref.Kind == clavex.FederationSPIDPlatform {
		// Preserve the installation's registration identifiers without managing
		// or projecting them into state.
		for _, field := range []string{"vat_number", "ipa_code"} {
			if value, exists := current.Settings[field]; exists {
				wire[field] = value
			}
		}
	}
	for k, v := range desired {
		if current.Settings != nil && slices.Contains(strings.Fields(spec.immutable), k) && !sameFederationJSON(v, current.Settings[k]) {
			return fmt.Errorf("field %q is managed by the existing registration or credential lifecycle", k)
		}
		wire[k] = v
	}
	if !sameFederationJSON(federationJSON(desired), federationJSON(projectFederationSettings(current, spec, desired))) || current.Settings == nil || current.Revision == 0 && isRevisionedSettings(ref.Kind) {
		current, err = r.client.Federation.SaveConfiguration(ctx, ref, wire, current.Revision, current.PlatformRevision)
		if err != nil {
			return errors.New(federationAPIError(err))
		}
	}
	return setFederationState(plan, current, spec)
}

func (r *FederationSettingsResource) Delete(_ context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	resp.Diagnostics.AddWarning("Federation configuration retained", "Terraform detached this configuration. Operational disablement and revocation remain separate, authorized actions.")
}

func (r *FederationSettingsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, "/")
	state := federationSettingsModel{Kind: types.StringValue(parts[0])}
	switch {
	case len(parts) == 1 && (parts[0] == string(clavex.FederationPlatform) || parts[0] == string(clavex.FederationSPIDPlatform)):
		state.ID = types.StringValue(req.ID)
	case len(parts) == 2 && parts[1] != "":
		state.OrgID, state.ID = types.StringValue(parts[1]), types.StringValue(req.ID)
	case len(parts) == 3 && parts[1] != "" && parts[2] != "" && (parts[0] == string(clavex.FederationEnterpriseSAML) || parts[0] == string(clavex.FederationBrokerPolicy)):
		state.OrgID, state.ID = types.StringValue(parts[1]), types.StringValue(parts[2])
		if parts[0] == string(clavex.FederationBrokerPolicy) {
			state.RegistrationID = types.StringValue(parts[2])
		}
	default:
		resp.Diagnostics.AddError("Invalid federation import", "Use platform, spid_platform, kind/org_id, or enterprise_saml/org_id/provider_id and broker_identity_policy/org_id/registration_id.")
		return
	}
	ref, _, err := state.ref()
	if err != nil || ref.Kind == clavex.FederationEnterpriseSAML && len(parts) != 3 {
		resp.Diagnostics.AddError("Invalid federation import", "The ID must match the resource kind and scope.")
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func isRevisionedSettings(kind clavex.FederationConfigKind) bool {
	switch kind {
	case clavex.FederationSPID, clavex.FederationSPIDPlatform, clavex.FederationBundIDSAML, clavex.FederationEidas:
		return false
	default:
		return true
	}
}

func projectFederationSettings(snapshot *clavex.FederationConfigSnapshot, spec federationSettingsSpec, keys clavex.FederationConfiguration) clavex.FederationConfiguration {
	out := make(clavex.FederationConfiguration)
	for _, k := range strings.Fields(spec.fields) {
		v, found := snapshot.Settings[k]
		if keys != nil {
			if _, tracks := keys[k]; !tracks {
				continue
			}
			if !found {
				v = json.RawMessage("null")
			}
		} else if !found {
			continue
		}
		out[k] = v
	}
	return out
}

func federationJSON(doc clavex.FederationConfiguration) json.RawMessage {
	data, _ := json.Marshal(doc)
	return normalizeFederationJSON(data)
}

func normalizeFederationJSON(raw json.RawMessage) json.RawMessage {
	var value any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return nil
	}
	data, _ := json.Marshal(value)
	return data
}

func setFederationState(m *federationSettingsModel, result *clavex.FederationConfigSnapshot, spec federationSettingsSpec) error {
	var owned clavex.FederationConfiguration
	if !m.Settings.IsNull() && json.Unmarshal([]byte(m.Settings.ValueString()), &owned) != nil {
		return fmt.Errorf("invalid managed settings JSON")
	}
	projected := projectFederationSettings(result, spec, owned)
	encoded := federationJSON(projected)
	if _, err := federationDocument(string(encoded), spec); err != nil {
		return err
	}
	if !sameFederationJSON(encoded, json.RawMessage(m.Settings.ValueString())) {
		m.Settings = types.StringValue(string(encoded))
	}
	if m.Kind.ValueString() == string(clavex.FederationEnterpriseSAML) {
		if result.ID == "" {
			return fmt.Errorf("missing enterprise SAML provider ID")
		}
		m.ID = types.StringValue(result.ID)
	} else {
		id := m.Kind.ValueString()
		if !m.OrgID.IsNull() {
			id += "/" + m.OrgID.ValueString()
		}
		if !m.RegistrationID.IsNull() {
			id += "/" + m.RegistrationID.ValueString()
		}
		m.ID = types.StringValue(id)
	}
	m.Revision, m.PlatformRevision = types.Int64Value(result.Revision), types.Int64Value(result.PlatformRevision)
	if result.Modified != "" {
		m.Modified = types.StringValue(result.Modified)
	} else {
		m.Modified = types.StringNull()
	}
	return nil
}

func federationAPIError(err error) string {
	var api *clavex.APIError
	if errors.As(err, &api) {
		if api.StatusCode == 409 {
			return "Clavex rejected the revision or resource scope (HTTP 409). Refresh and review the changes before retrying."
		}
		return fmt.Sprintf("Clavex Admin API returned HTTP %d.", api.StatusCode)
	}
	return "Clavex Admin API request did not complete."
}
