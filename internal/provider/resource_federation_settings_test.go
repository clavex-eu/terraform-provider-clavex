package provider

import (
	"encoding/json"
	"testing"

	clavex "github.com/clavex-eu/clavex-sdk-go"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestFederationDocumentsRejectPrivateMaterial(t *testing.T) {
	for _, raw := range []string{
		"{\"client_secret\":\"value\"}",
		"{\"wallet_federation\":{\"required_marks\":{\"openid_wallet_provider\":[\"eyJheader.eyJclaim.signature\"]}}}",
		"{\"anchors\":[{\"keys\":[{\"kty\":\"RSA\",\"d\":\"private\"}]}]}",
		"{\"organization_name\":\"-----BEGIN PRIVATE KEY-----\"}",
	} {
		if _, err := federationDocument(raw, federationSettingsKinds["tenant"]); err == nil {
			t.Fatal("accepted credential material")
		}
	}
	if _, err := federationDocument("{\"historical_keys\":true,\"signing_credential_id\":\"00000000-0000-4000-8000-000000000099\"}", federationSettingsKinds["tenant"]); err != nil {
		t.Fatal(err)
	}
}

func TestFederationManagedSettingsProjection(t *testing.T) {
	spec := federationSettingsKinds[clavex.FederationTenant]
	m := federationSettingsModel{Kind: types.StringValue("tenant"), OrgID: types.StringValue("tenant-1"),
		Settings: types.StringValue("{ \"enabled\": false }")}
	current := &clavex.FederationConfigSnapshot{
		Settings: clavex.FederationConfiguration{"enabled": json.RawMessage("false"), "automatic_registration": json.RawMessage("true"),
			"private_key": json.RawMessage("\"unapproved data\"")},
		PlatformRevision: 2, Revision: 4,
	}
	if err := setFederationState(&m, current, spec); err != nil || m.Settings.ValueString() != "{ \"enabled\": false }" {
		t.Fatalf("equal public settings changed Terraform state: %v", err)
	}
	current.Settings["enabled"] = json.RawMessage("true")
	if err := setFederationState(&m, current, spec); err != nil || m.Settings.ValueString() != "{\"enabled\":true}" {
		t.Fatalf("managed drift missing: %v", err)
	}
	m.Settings = types.StringNull()
	if err := setFederationState(&m, current, spec); err != nil || m.Settings.ValueString() != "{\"automatic_registration\":true,\"enabled\":true}" {
		t.Fatalf("import did not project only supported settings: %v", err)
	}
}

func TestFederationJSONKeepsExactNumbers(t *testing.T) {
	a := normalizeFederationJSON(json.RawMessage("{\"z\":3, \"a\":{\"z\":2, \"a\":1}}"))
	if string(a) != "{\"a\":{\"a\":1,\"z\":2},\"z\":3}" {
		t.Fatalf("nested server JSON is not canonical: %s", a)
	}
	if sameFederationJSON(json.RawMessage("9007199254740992"), json.RawMessage("9007199254740993")) {
		t.Fatal("different integer values compare equal")
	}
}

func TestWalletFederationOptInState(t *testing.T) {
	spec := federationSettingsKinds[clavex.FederationTenant]
	for _, raw := range []string{`{"enabled":false}`, `{"wallet_federation":null}`, `{"wallet_federation":{"version":"draft-06","trust_anchor":"https://anchor.example","wallet_providers":["https://wallet.example"],"issuance_types":["https://issuer.example/type"]}}`} {
		got, err := federationDocument(raw, spec)
		if err != nil {
			t.Fatal(err)
		}
		if raw == `{"enabled":false}` && got["wallet_federation"] != nil {
			t.Fatal("profile enabled implicitly")
		}
	}
}
