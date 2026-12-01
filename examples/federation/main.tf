terraform {
  required_version = ">= 1.11"
  required_providers {
    clavex = { source = "clavex-eu/clavex" }
  }
}

provider "clavex" {
  base_url = var.base_url
}

variable "base_url" { type = string }
variable "org_id" { type = string }
variable "signing_credential_id" { type = string }
variable "anchor_entity_id" { type = string }
variable "anchor_rfc7638_thumbprint" { type = string }
variable "resolve_subject" { type = string }
data "clavex_federation_credential" "federation_signer" {
  org_id        = var.org_id
  credential_id = var.signing_credential_id
  purpose       = "openid-federation-signing"
}

resource "clavex_federation_settings" "organization" {
  kind   = "tenant"
  org_id = var.org_id

  settings_json = jsonencode({
    enabled                = true
    trust_anchor_mode      = false
    signing_credential_id  = data.clavex_federation_credential.federation_signer.id
    authority_hints        = [var.anchor_entity_id]
    automatic_registration = false
    explicit_registration  = true
    resolve_subjects       = [var.resolve_subject]
    historical_keys        = true
    anchors = [{
      entity_id = var.anchor_entity_id
      mode      = "pinned"
      pins      = [var.anchor_rfc7638_thumbprint]
    }]
  })
}
