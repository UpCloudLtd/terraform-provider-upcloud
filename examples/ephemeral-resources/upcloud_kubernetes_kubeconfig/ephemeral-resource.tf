# Get the cluster level kubeconfig
ephemeral "upcloud_kubernetes_kubeconfig" "cluster" {
  cluster = upcloud_kubernetes_cluster.example.id
}

# Set the Kubernetes provider credentials
provider "kubernetes" {
  client_certificate     = ephemeral.upcloud_kubernetes_kubeconfig.cluster.client_certificate
  client_key             = ephemeral.upcloud_kubernetes_kubeconfig.cluster.client_key
  cluster_ca_certificate = ephemeral.upcloud_kubernetes_kubeconfig.cluster.cluster_ca_certificate
  host                   = ephemeral.upcloud_kubernetes_kubeconfig.cluster.host
}

# Get the kubeconfig for users authenticating through the OIDC issuer "example-issuer" of the cluster
ephemeral "upcloud_kubernetes_kubeconfig" "oidc" {
  cluster        = upcloud_kubernetes_cluster.example.id
  authentication = "example-issuer"
  audience       = "example-client-id"
}
