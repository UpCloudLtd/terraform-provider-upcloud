variable "prefix" {
  default = "tf-acc-test-integration-"
  type    = string
}

variable "scrape_password" {
  default   = "Scraper-password-2"
  type      = string
  sensitive = true
}

resource "upcloud_managed_database_valkey" "valkey" {
  name  = "${var.prefix}valkey"
  title = "${var.prefix}valkey"
  plan  = "1x1xCPU-2GB"
  zone  = "fi-hel2"
}

resource "upcloud_managed_database_integration_endpoint" "metrics" {
  name = "${var.prefix}metrics"
  type = "prometheus"
  prometheus_properties = {
    basic_auth_username = "scraper-2"
    basic_auth_password = var.scrape_password
  }
}

resource "upcloud_managed_database_integration" "metrics" {
  service          = upcloud_managed_database_valkey.valkey.id
  type             = "prometheus"
  destination_uuid = upcloud_managed_database_integration_endpoint.metrics.id
}
