# Get the cluster level kubeconfig
data "upcloud_kubernetes_kubeconfig" "cluster" {
  cluster = upcloud_kubernetes_cluster.example.id
}

# Set the Kubernetes provider credentials
provider "kubernetes" {
  client_certificate     = data.upcloud_kubernetes_kubeconfig.cluster.client_certificate
  client_key             = data.upcloud_kubernetes_kubeconfig.cluster.client_key
  cluster_ca_certificate = data.upcloud_kubernetes_kubeconfig.cluster.cluster_ca_certificate
  host                   = data.upcloud_kubernetes_kubeconfig.cluster.host
}

# Get the kubeconfig for users authenticating through the OIDC issuer "example-issuer" of the cluster
data "upcloud_kubernetes_kubeconfig" "oidc" {
  cluster        = upcloud_kubernetes_cluster.example.id
  authentication = "example-issuer"
  audience       = "example-client-id"
}
