---
page_title: "Google Tag Manager Provider: Getting Started"
description: |-
  Configure authentication and manage Google Tag Manager resources with Terraform.
---

# Getting Started

Where to start depends on what you already have:

- **No Google Tag Manager account yet.** Follow every section of this guide in
  order.
- **An existing container whose tags you want to manage.** Set up the
  [Google Cloud project](#google-cloud-project) and
  [authentication](#authentication), then follow
  [Importing an Existing Container](importing-an-existing-container.md).
  Adding the provider does not change the container.

## Prerequisites

- Terraform 1.14 or later
- A Google account with access to the Google Tag Manager account, or permission
  to create one
- The [Google Cloud CLI](https://cloud.google.com/sdk/docs/install) for local use
- Go, to run `gtm-export` when importing an existing container

## Google Tag Manager account

A Google Cloud project and a Google Tag Manager account are separate resources.
Enabling the Google Tag Manager API in a Google Cloud project does not create a
Google Tag Manager account.

The Tag Manager API does not provide a method for creating accounts. Before
using this provider, [create an account and its first container in Google Tag
Manager](https://support.google.com/tagmanager/answer/14842164?hl=en). The
`gtm_account_settings` resource manages settings on that existing account, and
`gtm_container` creates additional containers under it.

## Google Cloud project

API requests are counted against a Google Cloud project, which must have the
Google Tag Manager API enabled. Any project you can manage works.

1. [Create a project](https://console.cloud.google.com/projectcreate), or select
   an existing one.
2. Enable the [Google Tag Manager API](https://console.cloud.google.com/apis/library/tagmanager.googleapis.com)
   in it, or run:

   ```shell
   gcloud services enable tagmanager.googleapis.com --project PROJECT_ID
   ```

The standard quota is 0.25 requests per second, which the provider follows by
default. See `requests_per_second` in the [provider documentation](../index.md).

## Authentication

### Local use

Use Application Default Credentials (ADC) with an OAuth client of your own.
Google blocks the Tag Manager scopes for the default client of
`gcloud auth application-default login`: the sign-in shows "This app is
blocked", so `--scopes` alone does not work.

In the project from the previous section, open
[Google Auth Platform](https://console.cloud.google.com/auth/overview):

1. Create the app configuration. Choose **External** as the audience, unless
   every user is in your Google Workspace organization.
2. Under **Audience**, add your Google account as a test user.
3. Under **Clients**, create a client with the application type
   **Desktop app**, and download its JSON file.

Sign in with that client:

```shell
gcloud auth application-default login \
  --client-id-file=client_secret.json \
  --scopes=https://www.googleapis.com/auth/cloud-platform,https://www.googleapis.com/auth/tagmanager.readonly,https://www.googleapis.com/auth/tagmanager.edit.containers
```

- Choose the Google account that has access to the Tag Manager account.
- Google warns that it has not verified the app, because you created it. Continue
  to sign in.
- Select every permission on the consent screen, including Tag Manager.
- `cloud-platform` is required by gcloud. Requests are counted against the project
  that owns the client, so you do not need to set a quota project.

Notes:

- While the app's publishing status is **Testing**, the sign-in expires after
  about seven days. Run the command again to renew it.
- The sign-in replaces your existing ADC, which other tools on the machine may
  also use. Run `gcloud auth application-default login` again to restore your
  usual account.
- The JSON file contains the client secret. Do not commit it.

For a short test, an OAuth access token also works: set it in
`GOOGLE_OAUTH_ACCESS_TOKEN`. Access tokens expire after one hour.

### CI

In CI, use Workload Identity Federation or service account impersonation. Add
the service account's email address as a user in Google Tag Manager and grant
the Account and Container permissions required for the operations you will
perform. If Google Tag Manager rejects the address as not matching a Google
account, use an OAuth client as described above instead.

JSON configured through `credentials` or `GOOGLE_CREDENTIALS` must contain service
account or authorized user credentials. Credential files and Workload Identity
Federation should be configured through Application Default Credentials using
`GOOGLE_APPLICATION_CREDENTIALS`.

## Provider configuration

```hcl
terraform {
  required_version = ">= 1.14.0"

  required_providers {
    gtm = {
      source  = "1keiuu/google-tag-manager"
      version = "~> 0.1"
    }
  }
}

provider "gtm" {}
```

## Read accounts and containers

```hcl
data "gtm_accounts" "available" {}

data "gtm_containers" "available" {
  parent = "accounts/123456"
}
```

List data sources retrieve all pages by default. For large accounts, set
`all_pages = false` and use `page_token` to retrieve one page at a time.

## Create a container

Set `parent` to the API-relative path of an existing Google Tag Manager account
to create a container under that account.

```hcl
resource "gtm_container" "website" {
  parent        = "accounts/123456"
  name          = "www.example.com"
  usage_context = ["web"]
}
```

## Manage workspace resources

v2 tags, triggers, and variables use a workspace as their parent.

```hcl
resource "gtm_workspace" "site" {
  parent = "accounts/123456/containers/789012"
  name   = "Production changes"
}

resource "gtm_folder" "analytics" {
  parent = gtm_workspace.site.id
  name   = "Analytics"
}
```

Recursive `Parameter` and `Condition` values are configured through JSON
attributes such as `parameter_json` and `filter_json`. Use `jsonencode` to
generate JSON safely from HCL values.

Structured JSON attributes are marked sensitive to hide their values in
Terraform output and logs. Sensitivity does not encrypt state. When GTM
parameters or templates contain tokens, credentials, or custom code, use an
encrypted remote backend and restrict access to state.

## Import resources

To import a whole workspace, see
[Importing an Existing Container](importing-an-existing-container.md).

Import resources by their API-relative path.

```shell
terraform import gtm_workspace.site accounts/123456/containers/789012/workspaces/3
```

Built-in variables append the variable type to the path.

```shell
terraform import gtm_built_in_variable.page_url \
  accounts/123456/containers/789012/workspaces/3/built_in_variables/pageUrl
```

## Invoke actions

Publishing container versions, synchronizing workspaces, running Quick Preview,
and resolving conflicts are Terraform actions. Action results are not stored in
Terraform state; read persistent results through the corresponding data source.

```hcl
action "gtm_publish_container_version" "production" {
  config {
    path = "accounts/123456/containers/789012/versions/4"
  }
}
```

```shell
terraform apply -invoke=action.gtm_publish_container_version.production
```
