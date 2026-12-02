# clavex_federation_settings

Manages existing Clavex federation settings through the authorized Admin API. Declare one resource per scope. Assign ownership of individual top-level fields through `settings_json = jsonencode({...})`. Omitted fields remain under their existing authority. Nested values, including anchors, are managed as whole values. Use an explicit JSON null or empty list when the API supports clearing a field.

| `kind` | Scope and import ID | Managed fields |
| --- | --- | --- |
| `platform` | Installation. Import `platform` after SQL authority activation. | Enablement, entity and organization metadata, platform trust anchors and key pins, authority hints, registration options, signing credential ID, required RP/OP marks. |
| `tenant` | Organization. Import `tenant/<org_id>`. | Platform-equivalent settings at tenant scope, shared anchors, Resolve subjects, Historical Keys. |
| `enterprise_saml` | Organization and provider. Import `enterprise_saml/<org_id>/<provider_id>`. | Existing PKCE client ID, pinned IdP metadata HTTPS source and digest, tenant signing and encryption references, assertion encryption policy, assurance, attributes and identity policy. An existing provider that was configured with uploaded metadata can be imported and keeps that metadata. |
| `broker_identity_policy` | Existing upstream registration. Set `registration_id`. Import `broker_identity_policy/<org_id>/<registration_id>`. | Verified OIDC/OAuth policy for supported enterprise, social, CIE and BundID broker registrations. Issuer, verified public signing key, assurance, lifecycle flags, role policy and optional federation registration mode. |
| `sweden_connect` | Organization singleton. Import `sweden_connect/<org_id>` after SQL activation. | Enablement, deployed public identity, signed trust feed, LoA, sector, entity categories, UI metadata and identity policy. Existing registration identity and managed credential slots remain with the operational workflow. |
| `spid`, `spid_platform` | Tenant `spid/<org_id>` or installation `spid_platform`. | Tenant assurance, attribute set and activation. Installation public organization metadata. Registered identity and custody are preserved. |
| `bundid_saml`, `eidas` | Import the installed registration with `<kind>/<org_id>`. | Existing registration's administrative settings, assurance, public organization metadata and activation. Planned changes preserve registered identifiers and cryptographic custody. |
| `spid_identity_policy`, `bundid_saml_identity_policy`, `eidas_identity_policy` | Organization, import `<kind>/<org_id>`. | Each scheme's existing lifecycle policy, trusted issuer or certificate pin where applicable, and its implemented linking and matching options. |

The resource exports `id`, `revision`, `platform_revision` and a legacy `updated_at` where the server returns one. A pre-existing singleton must be imported. A managed setting changed after the plan causes an apply error. Revisioned endpoints also enforce the expected revision atomically on the server. Legacy SPID, BundID SAML and eIDAS registration endpoints expose timestamps without atomic revision preconditions. Serialize changes to those legacy settings.

An imported resource initially owns the supported public fields returned by the API. Review the import plan and choose which fields Terraform should continue to own. Destroy detaches the resource without disabling its provider, deleting credentials, or revoking trust. Scope changes require a separate resource address. Activation, credential provisioning and rotation, enrollment approval, account linking, and emergency revocation use their existing authorized operator workflows.


See the [configuration example](../../examples/federation/main.tf) for pinned anchors, credential lookup and declarations. Use the existing least-privilege authentication path. For instance-wide or human-only operations provide an independently authorized management principal. Tenant automation does not gain platform or operator permissions by using Terraform.

Wallet Federation is an experimental opt-in `wallet_federation` tenant setting.
Its explicit `version` must be `draft-06`. Omit the field for stable defaults;
set it to `null` explicitly to disable. Existing unmanaged fields remain intact.
Use only public entity URLs, Trust Mark type URLs and managed credential references.
Never put attestations, bearer tokens or private keys in the document or state.
SPIFFE WIT authentication uses the existing runtime workload credential transport,
not declarative private key or attestation state. Policies require explicit tenant
binding and policy pin; Terraform does not provision WIT bearer/holder material.
