variable "metrics_password" {
  type      = string
  sensitive = true
}

resource "upcloud_managed_database_integration_endpoint" "metrics" {
  name = "metrics"
  type = "prometheus"
  prometheus_properties = {
    basic_auth_username = "scraper"
    basic_auth_password = var.metrics_password
  }
}

resource "upcloud_managed_database_integration_endpoint" "syslog" {
  name = "syslog"
  type = "rsyslog"
  rsyslog_properties = {
    server = "syslog.example.com"
    port   = 514
    format = "rfc5424"
    tls    = false
  }
}
