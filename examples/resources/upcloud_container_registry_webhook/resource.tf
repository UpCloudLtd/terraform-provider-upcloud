# secret_wo is write-only and needs Terraform 1.11 or later.
variable "webhook_secret" {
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

resource "upcloud_container_registry_webhook" "example" {
  registry_id = upcloud_container_registry.example.id
  name        = "example-hook"
  url         = "https://example.com/registry-events"
  secret_wo   = var.webhook_secret
  # Increase the version to replace the webhook with a new secret.
  secret_wo_version = 1

  headers = {
    X-Env = "dev"
  }
}
