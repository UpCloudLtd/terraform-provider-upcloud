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

# Ephemeral, so the plan does not hold it.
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

resource "upcloud_container_registry" "this" {
  name                    = "${var.prefix}life"
  region                  = var.region
  tier                    = var.tier
  access_mode             = "public"
  anonymous_pulls_allowed = true

  labels = {
    env  = "tf-acc-test"
    step = "update"
  }
}

resource "upcloud_container_registry_user" "ops" {
  registry_id         = upcloud_container_registry.this.id
  username            = "ops-bot"
  permissions         = ["read", "create", "delete"]
  display_name        = "Ops bot two"
  email               = "ops-bot@example.com"
  description         = "tf-acc-test lifecycle user"
  password_wo         = var.password
  password_wo_version = 1
}

resource "upcloud_container_registry_webhook" "hook" {
  registry_id = upcloud_container_registry.this.id
  name        = "tf-acc-test-lifecycle"
  url         = "https://example.com/tf-acc-test/two"

  headers = {
    X-Env   = "two"
    X-Extra = "yes"
  }

  secret_wo         = var.secret
  secret_wo_version = 1
}

resource "upcloud_container_registry_ip_allowlist_entry" "docs" {
  registry_id = upcloud_container_registry.this.id
  cidr        = "192.0.2.0/24"
  description = "tf-acc-test documentation range"
}
