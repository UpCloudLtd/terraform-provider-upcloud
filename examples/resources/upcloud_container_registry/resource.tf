# Write-only arguments of the registry child resources need Terraform 1.11 or later.
resource "upcloud_container_registry" "example" {
  name                    = "example-registry"
  region                  = "europe-1"
  tier                    = "starter_beta"
  access_mode             = "public"
  anonymous_pulls_allowed = false

  labels = {
    env = "dev"
  }
}
