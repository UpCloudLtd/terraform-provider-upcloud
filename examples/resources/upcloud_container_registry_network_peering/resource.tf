# Network peering requires a registry tier that supports private access and a network with a router.
resource "upcloud_router" "example" {
  name = "example-registry-router"
}

resource "upcloud_network" "example" {
  name   = "example-registry-network"
  zone   = "de-fra1"
  router = upcloud_router.example.id

  ip_network {
    address = "172.16.1.0/24"
    dhcp    = true
    family  = "IPv4"
  }
}

resource "upcloud_container_registry" "example" {
  name        = "example-registry"
  region      = "europe-1"
  tier        = "pro_beta"
  access_mode = "dual"
}

resource "upcloud_container_registry_network_peering" "example" {
  registry_id  = upcloud_container_registry.example.id
  network_uuid = upcloud_network.example.id
  network_cidr = "172.16.1.0/24"
  zone         = "de-fra1"
}
