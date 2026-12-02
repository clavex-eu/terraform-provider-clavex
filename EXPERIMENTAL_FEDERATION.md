# Experimental federation profiles

Wallet Federation draft-06 is explicitly opt-in. Use the existing tenant
Federation configuration API with `wallet_federation` containing `version:
"draft-06"`, a preauthorized `trust_anchor`, public wallet-provider/issuer entity
URLs and issuance types or verifier queries. Omit/null the setting for stable
Final behavior. Existing optimistic revision and tenant authorization apply.
Never send attestations, tokens, private keys or raw subject identifiers as
configuration. The management API and SDKs do not provision wallet instances.

SPIFFE WIT uses the existing token endpoint with registered method `spiffe_wit`,
`client_credentials`, exact registered scopes, `OAuth-Client-Attestation` and
`OAuth-Client-Attestation-PoP`. WIT and holder proof stay ephemeral and outside
management configuration and Terraform state. A version-3 installation trust
policy, tenant policy digest, exact client/identity binding and the pinned Redis
process replay authority are required. No pin means unavailable, not fallback.
WIT authentication does not turn the resulting bearer access token into a
sender-constrained token, user session or management identity.

Both capabilities are experimental and default-disabled. Existing licence,
trust, authorization and custody boundaries still apply. No certification claim
is implied. No existing tenant is enabled merely by upgrading.
