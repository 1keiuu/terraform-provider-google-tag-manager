# Changelog

All notable changes to this project are documented in this file.

## [Unreleased]

### Fixed

- Detect values removed in GTM. A refresh now sets fields that GTM no longer returns to null, so `terraform plan`
  shows the difference from the configuration. Fields that hold their default value, such as `false` or `""`, are
  not affected, because GTM omits them from responses.
- Keep the configured text of `*_json` attributes when GTM returns the same JSON with different spacing or key
  order. Formatted JSON, such as a heredoc, previously failed with "Provider produced inconsistent result after
  apply".
- Show `id`, `path`, object IDs such as `tag_id`, and `tag_manager_url` with their current values in update plans
  instead of "known after apply".
- Keep optional values that the configuration leaves out when a resource is updated. Updates replace the whole GTM
  object, so renaming an imported tag without `parameter_json` removed its parameters. When `type` changes, parameters
  and trigger conditions of the previous type are not kept.
- Plan an update that clears an optional attribute after it is removed from the configuration. Previously the plan
  showed no difference. This applies once the provider has created or updated the resource with this version; until
  then, set the attribute to an empty value, such as `""` or `"[]"`, to clear it.
- Keep the existing account settings that the configuration leaves out when `gtm_account_settings` is created.

### Added

- The `gtm-export` command, which writes the configuration and `import` blocks for every object in an existing
  workspace, and a guide for importing an existing container. `gtm_imports.tf` and the command output say to
  delete the file after the import, because a leftover `import` block makes removing its resource fail.
- Getting Started covers creating the Google Cloud project and local sign-in with your own OAuth client. The
  previous `gcloud auth application-default login --scopes` command was rejected by gcloud without the
  `cloud-platform` scope, and Google blocks the Tag Manager scopes for the default gcloud client.
- A guide for running `terraform plan` and `terraform apply` from GitHub Actions with Workload Identity Federation,
  including adding the service account to GTM with `gtm_user_permission`.
- Example usage for containers, account settings, folders, built-in variables, triggers and tags, and import
  instructions for every resource in the documentation. The existing examples were not shown before.
- The discovery drift workflow writes the added and removed API methods, schemas and fields to the job summary.
- A test that checks the embedded discovery documents against `internal/discovery/SHA256SUMS`.

### Security

- Use Go 1.26.12 / 1.27.5 and update golang.org/x/net to v0.64.0 to address GO-2026-7051 and GO-2026-7052.

## [0.1.7] - 2026-11-15

### Fixed

- Preserve the prior state when a successful update returns values that cannot be stored in Terraform state.
- Keep the prior state when an update fails, instead of saving the planned values with `id`, `path` and the other
  computed attributes null, which made every later refresh fail with `path "" does not provide path`.

### Security

- Update OpenTelemetry dependencies for the attribute length limit advisory.

## [0.1.6] - 2026-11-14

### Security

- Use Go 1.26.11 / 1.27.4 to address GO-2026-6859, update golang.org/x/net
  to v0.62.0 for GO-2026-6860 and GO-2026-6866, and update golang.org/x/crypto
  to v0.59.0 to exclude the unmaintained OpenPGP packages covered by GO-2026-5932.

## [0.1.5] - 2026-11-03

### Security

- Update golang.org/x/net to v0.60.0 and use Go 1.26.10 / 1.27.3 for builds
  and CI to address HTTP/2 and certificate verification vulnerabilities.

## [0.1.4] - 2026-11-03

### Fixed

- Preserve configured custom template data when GTM removes a leading UTF-8 BOM, rewrites JSON escaping, adds blank lines around
  JavaScript sections, or removes the terms-of-service header, preventing inconsistent apply results
  and recurring template data differences after refresh.

## [0.1.1] - [0.1.3] - 2026-09-10

Release workflow and documentation changes only.

## [0.1.0] - 2026-09-10

### Added

- Complete Google Tag Manager API v1 and v2 provider surface.
- Application Default Credentials, validated service account and authorized
  user credential JSON, OAuth access tokens, and service account impersonation.
- Discovery coverage, HTTP contract, schema, and retry tests.

### Security

- Restricted authenticated API requests to the canonical Google Tag Manager
  endpoint.
- Marked structured JSON attributes as sensitive and hardened the signed
  release workflow and dependency checks.
