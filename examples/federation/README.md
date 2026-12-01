# Federation automation example

Build the local provider as `terraform-provider-clavex` and configure the CLI development override for `clavex-eu/clavex`. Supply the existing management credential using `CLAVEX_API_KEY` or `CLAVEX_TOKEN` through your authorized automation environment. Use an isolated organization and a legitimately established anchor pin and pre-provisioned signing credential. Import existing organization authority with `terraform import clavex_federation_settings.organization tenant/<org_id>` before applying.
