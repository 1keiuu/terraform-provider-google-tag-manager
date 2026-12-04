resource "gtm_trigger" "sign_up" {
  parent = "accounts/123456/containers/789012/workspaces/3"
  name   = "Event - sign_up"
  type   = "customEvent"

  custom_event_filter_json = jsonencode([
    {
      type = "equals"
      parameter = [
        { type = "template", key = "arg0", value = "{{_event}}" },
        { type = "template", key = "arg1", value = "sign_up" },
      ]
    }
  ])
}
