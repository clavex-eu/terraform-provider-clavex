# Explicit opt-in example. No tokens/attestations/private keys in state.
variable "org_id" { type = string }
variable "trust_anchor" { type = string }
variable "wallet_provider" { type = string }
variable "issuance_vct" { type = string }
resource "clavex_federation_settings" "wallet_experimental" {
  kind   = "tenant"
  org_id = var.org_id
  settings_json = jsonencode({
    wallet_federation = {
      version          = "draft-06"
      trust_anchor     = var.trust_anchor
      wallet_providers = [var.wallet_provider]
      issuance_types   = [var.issuance_vct]
    }
  })
}
