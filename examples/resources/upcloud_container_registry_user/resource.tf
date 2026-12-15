# password_wo is write-only and needs Terraform 1.11 or later.
# Terraform stores a variable that is only sensitive in the plan, so make it ephemeral too.
variable "deploy_password" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "upcloud_container_registry" "example" {
  name        = "example-registry"
  region      = "europe-1"
  tier        = "starter_beta"
  access_mode = "public"
}

resource "upcloud_container_registry_user" "deploy" {
  registry_id  = upcloud_container_registry.example.id
  username     = "deploy-bot"
  permissions  = ["read", "create"]
  display_name = "Deploy bot"
  password_wo  = var.deploy_password
  # Increase the version to send a new password.
  password_wo_version = 1
}
