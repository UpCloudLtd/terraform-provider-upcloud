variable "metrics_password" {
  type      = string
  sensitive = true
}

resource "upcloud_managed_database_postgresql" "example" {
  name  = "postgres"
  title = "postgres"
  plan  = "1x1xCPU-2GB-25GB"
  zone  = "pl-waw1"
}

resource "upcloud_managed_database_integration_endpoint" "metrics" {
  name = "metrics"
  type = "prometheus"
  prometheus_properties = {
    basic_auth_username = "scraper"
    basic_auth_password = var.metrics_password
  }
}

resource "upcloud_managed_database_integration" "metrics" {
  service          = upcloud_managed_database_postgresql.example.id
  type             = "prometheus"
  destination_uuid = upcloud_managed_database_integration_endpoint.metrics.id
}

resource "upcloud_managed_database_opensearch" "logs" {
  name  = "opensearch-logs"
  title = "opensearch-logs"
  plan  = "1x2xCPU-4GB-80GB-1D"
  zone  = "pl-waw1"
}

resource "upcloud_managed_database_integration" "logs" {
  service          = upcloud_managed_database_postgresql.example.id
  type             = "logs"
  destination_uuid = upcloud_managed_database_opensearch.logs.id

  logs_properties = {
    opensearch_index_prefix   = "postgres-logs-"
    opensearch_index_days_max = 7
  }
}
