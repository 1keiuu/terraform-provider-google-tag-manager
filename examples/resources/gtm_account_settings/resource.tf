# The account must already exist. Removing this resource does not delete it.
resource "gtm_account_settings" "main" {
  path       = "accounts/123456"
  name       = "Example Inc."
  share_data = false
}
