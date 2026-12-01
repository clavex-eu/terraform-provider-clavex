# clavex_federation_credential

Looks up a managed federation credential by exact `credential_id` and `purpose`. Set `org_id` to the owning organization or omit it for the platform store. The Admin API enforces access to the selected store. The data source returns only the opaque ID, purpose, public certificate SHA-256 fingerprint, validity and lifecycle state. Private key material and credential operations remain in managed custody.
