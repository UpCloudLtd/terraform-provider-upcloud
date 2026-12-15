# Ephemeral resources need Terraform 1.10 or later. Write-only arguments need 1.11 or later.
resource "upcloud_container_registry" "example" {
  name        = "example-registry"
  region      = "europe-1"
  tier        = "starter_beta"
  access_mode = "public"
}

# Read the admin credentials. Terraform does not store them in the plan or the state.
ephemeral "upcloud_container_registry_credentials" "admin" {
  registry_id = upcloud_container_registry.example.id
}

# Pass the admin password to a write-only argument.
resource "upcloud_container_registry_user" "mirror" {
  registry_id         = upcloud_container_registry.example.id
  username            = "mirror-bot"
  permissions         = ["read"]
  password_wo         = ephemeral.upcloud_container_registry_credentials.admin.password
  password_wo_version = 1
}
