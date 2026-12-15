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

variable "zone" {
  type = string
}

variable "cidr" {
  type = string
}

variable "access_mode" {
  type = string
}

resource "upcloud_router" "this" {
  name = "${var.prefix}router"
}

resource "upcloud_network" "this" {
  name   = "${var.prefix}network"
  zone   = var.zone
  router = upcloud_router.this.id

  ip_network {
    address = var.cidr
    dhcp    = true
    family  = "IPv4"
  }
}

resource "upcloud_container_registry" "this" {
  name        = "${var.prefix}peer"
  region      = var.region
  tier        = var.tier
  access_mode = var.access_mode
}

resource "upcloud_container_registry_network_peering" "this" {
  registry_id  = upcloud_container_registry.this.id
  network_uuid = upcloud_network.this.id
  network_cidr = var.cidr
  zone         = var.zone
}
