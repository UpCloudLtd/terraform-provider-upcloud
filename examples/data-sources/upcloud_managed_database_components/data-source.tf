# Use data source to read the connection details of the components of a Managed PostgreSQL Database

variable "metrics_password" {
  type      = string
  sensitive = true
}

resource "upcloud_managed_database_postgresql" "example" {
  name  = "postgres-example"
  title = "postgres-example"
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

# Read the components of the service. The data source depends on the integration so
# that the `prometheus` component is available when the components are read.
data "upcloud_managed_database_components" "example" {
  service = upcloud_managed_database_postgresql.example.id

  depends_on = [upcloud_managed_database_integration.metrics]
}

output "prometheus_host" {
  value = one([for c in data.upcloud_managed_database_components.example.components : c.host if c.component == "prometheus"])
}
