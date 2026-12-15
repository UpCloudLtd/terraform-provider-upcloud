variable "prefix" {
  default = "tf-acc-test-cr-"
  type    = string
}

variable "region" {
  type = string
}

variable "tier" {
  default = "starter_beta"
  type    = string
}

# Ephemeral: a sensitive variable alone is stored in the plan.
variable "password" {
  type      = string
  sensitive = true
  ephemeral = true
}

# Ephemeral, as the password.
variable "secret" {
  type      = string
  sensitive = true
  ephemeral = true
}

variable "password_version" {
  type = number
}

variable "secret_version" {
  type = number
}

resource "upcloud_container_registry" "this" {
  name        = "${var.prefix}secrets"
  region      = var.region
  tier        = var.tier
  access_mode = "public"
}

ephemeral "upcloud_container_registry_credentials" "admin" {
  registry_id = upcloud_container_registry.this.id
}

resource "upcloud_container_registry_user" "deploy" {
  registry_id         = upcloud_container_registry.this.id
  username            = "deploy-bot"
  permissions         = ["read"]
  password_wo         = var.password
  password_wo_version = var.password_version
}

# The ephemeral admin password feeds a write-only argument.
resource "upcloud_container_registry_user" "mirror" {
  registry_id         = upcloud_container_registry.this.id
  username            = "mirror-bot"
  permissions         = ["read"]
  password_wo         = ephemeral.upcloud_container_registry_credentials.admin.password
  password_wo_version = 1
}

resource "upcloud_container_registry_webhook" "hook" {
  registry_id       = upcloud_container_registry.this.id
  name              = "tf-acc-test-hook"
  url               = "https://example.com/tf-acc-test"
  secret_wo         = var.secret
  secret_wo_version = var.secret_version
}
