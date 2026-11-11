# Directional trust and delegation configuration — integration candidate

These resources configure Clavex, not AWS credentials. Use the matching A2d.2i API/schema. The provider and updated Go SDK are local candidates; publish/consume a reviewed SDK release before distributing a provider that depends on the new methods.

`clavex_cross_org_trust` keeps `org_id` as SOURCE, adds explicit `target_org_slug`, target UUID, client allowlist, TTL/MFA/state and computed revision. `trusted_org_slug` is deprecated and never used to infer direction. Existing records import as `<source_org_id>/<trust_id>`, including inactive records. Schema-v0 state upgrades preserve old values without inferring a target; Read resolves the retained record by source/id. Missing historical source/id is a migration error requiring verified re-import, not a guess.

Updates use prior state revision with If-Match, not destroy/recreate. A stale policy is an error. An effective root change revokes dependent P bindings. Delete conditionally deactivates the root and retains its UUID/history. `is_active=true` restores only the legacy relationship, never old P/G/H. Inspect plan/drift and propose a new P version explicitly.

## Configuration and bilateral approvals

Supply distinct admin JWTs through sensitive provider inputs/environment; never literal token values in configuration. Credentials are provider inputs, not resource attributes. The acceptance test checks resulting state for credentials and runtime-token fields.

```hcl
variable "admin_a" {
  type      = string
  sensitive = true
}
variable "admin_b" {
  type      = string
  sensitive = true
}
provider "clavex" {
  alias    = "a"
  base_url = "https://id.example.test"
  token    = var.admin_a
}
provider "clavex" {
  alias    = "b"
  base_url = "https://id.example.test"
  token    = var.admin_b
}
resource "clavex_cross_org_trust" "ab" {
  provider           = clavex.a
  org_id             = var.source_org_id
  target_org_slug    = var.target_org_slug
  allowed_client_ids = [var.actor_client_id]
  allowed_scopes     = ["read"]
  require_mfa        = false
  is_active          = true
}
resource "clavex_delegation_binding" "ab" {
  provider = clavex.a
  org_id   = var.source_org_id
  trust_id = clavex_cross_org_trust.ab.id
  revoked  = false
  spec_json = jsonencode({
    source_profile        = "public_dpop"
    source_client         = var.source_client_id
    actor_client          = var.actor_client_id
    resource              = var.resource_client_id
    scopes                = ["read"]
    expires_at            = var.absolute_expiry_rfc3339
    max_token_ttl_seconds = 60
    proof_ttl_seconds     = 30
    max_grant_ttl_seconds = 600
    require_mfa           = false
    allowed_acr           = []
    authority_mode        = "fresh_parent"
    authorization_basis   = "user_consent"
  })
}
resource "clavex_delegation_approval" "a" {
  provider   = clavex.a
  org_id     = var.source_org_id
  binding_id = clavex_delegation_binding.ab.id
  version    = clavex_delegation_binding.ab.version
}
resource "clavex_delegation_approval" "b" {
  provider   = clavex.b
  org_id     = var.target_org_id
  binding_id = clavex_delegation_binding.ab.id
  version    = clavex_delegation_binding.ab.version
}
```

The `var.*` identifiers are deliberate application-specific inputs. Neither provider alias can approve another tenant. Spec JSON is strictly decoded to configuration fields; unknown fields/modes/bases are rejected. No G/H/D, subject token, refresh token, user consent or runtime secret is modelled as a Terraform resource.

P imports as `<source_org_id>/<binding_id>`. Policy changes require the exact current version, create a new version and clear approvals. Setting `revoked=true` withdraws the current version; do policy edits and revocation separately. Setting false proposes a new version, never restores old consent. The ordinary reactivation sequence for a provider-managed root is: root `is_active=true`; P replacement spec with `reactivate_relation=false`; both explicit approvals; fresh user consent. API-level bilateral relation reactivation is also supported through `reactivate_relation=true` on an inactive root, but do not leave the separately managed root's desired state false or Terraform will correctly detect/undo that state drift.

An approval pins the exact P version. Updating its version approves only that tenant's new policy; revoking/deleting an approval withdraws P as a whole. An old approval's destroy cannot revoke a newer policy version. Read detects withdrawn/stale approval, rather than inventing continued approval. Review plans under both administrations; storing both identities in one workspace is a test convenience, not required organizational separation.

Legacy unversioned trust DELETE remains available to old clients; new provider operations use conditional Update. Database/history rollback is not a policy restoration mechanism. Follow the externally managed quarantine/epoch runbook for restores.
