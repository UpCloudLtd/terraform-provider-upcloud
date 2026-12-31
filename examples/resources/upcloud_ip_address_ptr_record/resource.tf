resource "upcloud_server" "example" {
  hostname = "terraform.example.tld"
  zone     = "de-fra1"
  plan     = "1xCPU-2GB"
  metadata = true

  template {
    storage = "Ubuntu Server 24.04 LTS (Noble Numbat)"
  }

  network_interface {
    type = "public"
  }

  network_interface {
    type              = "public"
    ip_address_family = "IPv6"
  }
}

# PTR records of the public IPv4 and IPv6 addresses of a server.
resource "upcloud_ip_address_ptr_record" "ipv4" {
  ip_address = upcloud_server.example.network_interface[0].ip_address
  ptr_record = "terraform.example.tld"
}

resource "upcloud_ip_address_ptr_record" "ipv6" {
  ip_address = upcloud_server.example.network_interface[1].ip_address
  ptr_record = "terraform.example.tld"
}

# PTR record of a floating IP address assigned to the server.
resource "upcloud_floating_ip_address" "example" {
  mac_address = upcloud_server.example.network_interface[0].mac_address
}

resource "upcloud_ip_address_ptr_record" "floating" {
  ip_address = upcloud_floating_ip_address.example.ip_address
  ptr_record = "floating.example.tld"
}
