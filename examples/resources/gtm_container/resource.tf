resource "gtm_container" "web" {
  parent        = "accounts/123456"
  name          = "example.com"
  usage_context = ["web"]
}
