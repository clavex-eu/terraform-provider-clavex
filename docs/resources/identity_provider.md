# clavex_identity_provider

Manage an upstream OAuth/OIDC connector using the installed connector's
registration contract. Import uses `<organization UUID>/<provider UUID>`.
Tenant permissions and provider policies apply at the server.

Terraform 1.11 or later is required for `client_secret`. Pass it through an
ephemeral variable. For intentional rotation increment `client_secret_version`
and supply the replacement. Reads and imports do not recover stored secrets.
The version-zero state upgrader copies configuration fields and discards the
stored secret. Prior state backups and plans can still contain it.

The provider compares the resource update time before changing a registration.
It requires a refresh after an observed conflicting change. Administrative
disablement and deletion use the Admin API, outside Terraform lifecycle.
A Terraform destroy detaches the registration from state.

Use `clavex_federation_settings` for enterprise SAML and for the common identity
policy of an existing connector. That resource manages public settings and
credential references through the Admin API.
