variable "ca_certificate_path" {
  type = string
}

resource "upcloud_loadbalancer_authority_certificate_bundle" "lb_cb_a1" {
  name        = "lb-cb-a1-test"
  certificate = base64encode(file(var.ca_certificate_path))
}
