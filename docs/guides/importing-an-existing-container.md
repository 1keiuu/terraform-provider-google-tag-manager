---
page_title: "Google Tag Manager Provider: Importing an Existing Container"
description: |-
  Bring the tags, triggers, variables and other objects of an existing Google Tag Manager workspace under Terraform management.
---

# Importing an Existing Container

Adding the provider does not change an existing container. Terraform manages only
the objects that are in its state, so objects that you have not imported stay as
they are.

- Writing a resource for an existing object without importing it creates a new
  object.
- After an import, removing the resource from the configuration deletes the
  object in GTM. To stop managing an object without deleting it, use a
  [`removed` block](https://developer.hashicorp.com/terraform/language/block/removed)
  with `destroy = false`.

Try the steps below on a test container or a separate workspace first.

Before you start, set up a Google Cloud project and authentication as described
in [Getting Started](getting-started.md#google-cloud-project).

## Export a workspace

The `gtm-export` command reads a workspace and writes the configuration and an
`import` block for every object in it. It sends only read requests. Running it
requires Go.

```shell
go run github.com/1keiuu/terraform-provider-google-tag-manager/cmd/gtm-export@latest \
  -workspace accounts/123456/containers/789012/workspaces/3 \
  -out ./gtm
```

The IDs are in the URL of the workspace in the GTM UI. The command uses the same
Application Default Credentials and `GOOGLE_*` environment variables as the
provider.

It exports folders, built-in variables, custom templates, variables, triggers,
tags, Google tag configurations, clients, transformations and zones. Object types
that the container does not support are skipped and listed in the output. Accounts,
containers, environments and user permissions are not exported.

| File | Content |
| --- | --- |
| `gtm_workspace.tf` | The workspace path, used by all other files |
| `gtm_<type>.tf` | One resource for each object |
| `gtm_imports.tf` | One `import` block for each object |
| `templates/*.tpl` | Custom template code |

Existing files are never overwritten.

~> **Warning** The files contain GTM parameters and custom code in plain text,
including any credentials stored in them. Check them before committing.

## Import the objects

Add the [provider configuration](getting-started.md#provider-configuration) to the
output directory, then review the plan:

```shell
cd gtm
terraform init
terraform plan
```

The plan should end with `0 to add, 0 to change, 0 to destroy`. If it shows a
change, adjust the configuration before applying. Then import the objects:

```shell
terraform apply
```

Check that `terraform plan` shows `No changes`, then delete `gtm_imports.tf`.
While it exists, removing a resource from the configuration fails with
`Configuration for import target does not exist` instead of deleting the object.
Terraform suggests `-generate-config-out` in that message; do not use it, as
described below. To repeat the import later, keep a copy under a name that does
not end in `.tf`, such as `gtm_imports.tf.txt`; Terraform reads only `.tf` files.

The default limit of 0.25 requests per second follows the standard GTM quota. A
refresh sends about one request per object, so 200 objects take about 13 minutes.
If your project has a higher quota, set `requests_per_second` in the provider
configuration and `-requests-per-second` for the command.

## Attributes that are not configured

Optional attributes that were never in the configuration keep their current value
in GTM. Removing an attribute that was in the configuration clears it: the plan
shows an update with the new value as `(known after apply)`, because GTM can
replace a cleared value with its default.

The provider records which attributes are configured when it creates or updates an
object. An import alone does not record them, and neither did provider versions
up to 0.1.9. Until the first update of such an object, removing an attribute does
not clear it. Set it to an empty value instead, such as `""` or `"[]"`.

When `type` changes, `parameter_json` and the JSON attributes of a trigger are
not kept, because they describe the previous type. Configure them for the new
type.

## Terraform's generated configuration

`terraform plan -generate-config-out` is not recommended for this provider:

- Terraform writes `null # sensitive` for the `*_json` attributes, so the
  configuration does not contain the tag, trigger and variable settings.
- It adds `provider = google-tag-manager`, which fails when the provider has the
  local name `gtm`.

## After a version is created

Creating a container version deletes the workspace it was created from. Workspace
IDs are part of every object path, so Terraform then plans to create all objects
again. Do not apply that plan. Point the configuration to the new workspace and
import the objects again:

1. Change the workspace ID in `gtm_workspace.tf`.
2. Remove the old objects from the state. This does not change GTM. If the state
   contains other resources, remove only the GTM workspace objects.

   ```shell
   terraform state list
   terraform state rm <addresses>
   ```

3. Rename the copy of the import blocks back to `gtm_imports.tf`. Remove the
   blocks of objects that are no longer in the configuration, and add blocks for
   objects created since the export.
4. Run `terraform plan`, check that it only imports objects, and apply it.
5. Delete `gtm_imports.tf` again.
