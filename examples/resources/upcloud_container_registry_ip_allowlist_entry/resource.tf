resource "upcloud_container_registry" "example" {
  name        = "example-registry"
  region      = "europe-1"
  tier        = "starter_beta"
  access_mode = "public"
}

resource "upcloud_container_registry_ip_allowlist_entry" "office" {
  registry_id = upcloud_container_registry.example.id
  cidr        = "192.0.2.0/24"
  description = "Office network"
}
