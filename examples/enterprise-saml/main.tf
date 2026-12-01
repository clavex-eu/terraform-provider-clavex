terraform {
  required_providers {
    clavex = { source = "clavex-eu/clavex" }
  }
}

provider "clavex" {
  base_url = var.base_url
}

variable "base_url" { type = string }
variable "org_id" { type = string }
variable "oidc_client_id" { type = string }
variable "idp_entity_id" { type = string }
variable "idp_metadata_url" { type = string }
variable "idp_metadata_sha256" { type = string }
variable "authn_context" { type = string }
variable "signing_credential_id" { type = string }
variable "decryption_credential_id" { type = string }

data "clavex_federation_credential" "signing" {
  org_id        = var.org_id
  credential_id = var.signing_credential_id
  purpose       = "saml-request-signing"
}

data "clavex_federation_credential" "decryption" {
  org_id        = var.org_id
  credential_id = var.decryption_credential_id
  purpose       = "saml-decryption"
}

resource "clavex_federation_settings" "enterprise" {
  kind   = "enterprise_saml"
  org_id = var.org_id

  # Review the metadata and complete the remote IdP registration before enablement.
  settings_json = jsonencode({
    name               = "Enterprise SAML"
    enabled            = false
    client_id          = var.oidc_client_id
    issuer             = var.idp_entity_id
    metadata_url       = var.idp_metadata_url
    metadata_sha256    = var.idp_metadata_sha256
    authn_context      = var.authn_context
    signing_ref        = "managed:${data.clavex_federation_credential.signing.id}"
    encryption_ref     = "managed:${data.clavex_federation_credential.decryption.id}"
    require_encryption = true
    identity_policy    = "binding_only"
  })
}
