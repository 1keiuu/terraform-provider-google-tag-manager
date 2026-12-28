---
page_title: "Google Tag Manager Provider: Continuous Delivery with GitHub Actions"
description: |-
  Run terraform plan on pull requests and terraform apply on merge, authenticated with Workload Identity Federation.
---

# Continuous Delivery with GitHub Actions

This guide runs `terraform plan` on pull requests and `terraform apply` when
changes are merged to `main`. The workflow authenticates with Workload Identity
Federation, so no key or token is stored in GitHub.

You need a Google Cloud project with the Tag Manager API enabled and local
sign-in, as described in [Getting Started](getting-started.md). Replace
`PROJECT_ID`, `PROJECT_NUMBER`, `OWNER/REPOSITORY`, the account ID and the
container ID below with your own values.

## Create a service account

```shell
gcloud iam service-accounts create terraform-gtm --project PROJECT_ID
```

## Add the service account to Google Tag Manager

The user management screen of Google Tag Manager can reject a service account's
email address as not matching a Google account. Add it through the API instead,
with this provider.

Sign in locally with the `tagmanager.manage.users` scope added to the scopes in
[Getting Started](getting-started.md#local-use):

```shell
gcloud auth application-default login \
  --client-id-file=client_secret.json \
  --scopes=https://www.googleapis.com/auth/cloud-platform,https://www.googleapis.com/auth/tagmanager.readonly,https://www.googleapis.com/auth/tagmanager.edit.containers,https://www.googleapis.com/auth/tagmanager.manage.users
```

Apply this configuration from your machine, separately from the configuration
that CI runs:

```hcl
resource "gtm_user_permission" "ci" {
  parent        = "accounts/123456"
  email_address = "terraform-gtm@PROJECT_ID.iam.gserviceaccount.com"

  account_access_json = jsonencode({ permission = "user" })
  container_access_json = jsonencode([
    { containerId = "789012", permission = "edit" }
  ])
}
```

`edit` lets CI change workspaces. Use `publish` if CI also publishes versions.

## Store the state in Cloud Storage

Each CI run starts on a clean machine, so the state must be stored remotely.
Cloud Storage requires a billing account on the project.

```shell
gcloud storage buckets create gs://PROJECT_ID-tfstate \
  --project PROJECT_ID --location us-central1 \
  --uniform-bucket-level-access --public-access-prevention
gcloud storage buckets update gs://PROJECT_ID-tfstate --versioning
gcloud storage buckets add-iam-policy-binding gs://PROJECT_ID-tfstate \
  --member serviceAccount:terraform-gtm@PROJECT_ID.iam.gserviceaccount.com \
  --role roles/storage.objectAdmin
```

```hcl
terraform {
  backend "gcs" {
    bucket = "PROJECT_ID-tfstate"
    prefix = "gtm"
  }
}
```

The state contains tag parameters and custom code. Keep the bucket private.

## Let the repository use the service account

```shell
gcloud services enable sts.googleapis.com iamcredentials.googleapis.com --project PROJECT_ID

gcloud iam workload-identity-pools create github \
  --project PROJECT_ID --location global

gcloud iam workload-identity-pools providers create-oidc github-actions \
  --project PROJECT_ID --location global --workload-identity-pool github \
  --issuer-uri https://token.actions.githubusercontent.com \
  --attribute-mapping "google.subject=assertion.sub,attribute.repository=assertion.repository" \
  --attribute-condition "assertion.repository == 'OWNER/REPOSITORY'"

gcloud iam service-accounts add-iam-policy-binding \
  terraform-gtm@PROJECT_ID.iam.gserviceaccount.com \
  --project PROJECT_ID \
  --role roles/iam.workloadIdentityUser \
  --member "principalSet://iam.googleapis.com/projects/PROJECT_NUMBER/locations/global/workloadIdentityPools/github/attribute.repository/OWNER/REPOSITORY"
```

The attribute condition allows only workflows in that repository to use the
pool.

## Workflow

Commit `.terraform.lock.hcl` with hashes for the runner's platform, for example
`terraform providers lock -platform=linux_amd64 -platform=darwin_arm64`.

```yaml
name: terraform

on:
  pull_request:
  push:
    branches: [main]

permissions:
  contents: read
  id-token: write

concurrency:
  group: terraform
  cancel-in-progress: false

env:
  TF_IN_AUTOMATION: "true"
  TF_INPUT: "false"

jobs:
  terraform:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
      - uses: google-github-actions/auth@v3
        with:
          workload_identity_provider: projects/PROJECT_NUMBER/locations/global/workloadIdentityPools/github/providers/github-actions
          service_account: terraform-gtm@PROJECT_ID.iam.gserviceaccount.com
      - uses: hashicorp/setup-terraform@v4
        with:
          terraform_wrapper: false
      - run: terraform init
      - run: terraform plan -out=tfplan
      - if: github.event_name == 'push'
        run: terraform apply tfplan
```

The provider needs no authentication settings: `google-github-actions/auth`
writes credentials that the provider reads as Application Default Credentials.

- `concurrency` prevents two runs from changing the workspace at the same time.
- Pull requests from forks do not receive an `id-token`, so their plans fail to
  authenticate.
- Protect `main` with required reviews, because every merge is applied.

## Publishing and workspaces

The workflow changes a workspace; it does not publish. Publish with the
`gtm_publish_container_version` action, or in the Google Tag Manager UI.

Creating a version deletes its workspace and changes the IDs of all objects. See
[After a version is created](importing-an-existing-container.md#after-a-version-is-created).
