resource "gtm_tag" "sign_up_pixel" {
  parent            = "accounts/123456/containers/789012/workspaces/3"
  name              = "Custom HTML - sign_up pixel"
  type              = "html"
  firing_trigger_id = [gtm_trigger.sign_up.trigger_id]
  parent_folder_id  = gtm_folder.marketing.folder_id

  parameter_json = jsonencode([
    { type = "template", key = "html", value = "<script>console.log('sign_up');</script>" },
  ])
}
