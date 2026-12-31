variable "basename" {
  default = "tf-acc-test-k8s-"
  type    = string
}

variable "zone" {
  default = "fi-hel2"
  type    = string
}

variable "ver" {
  default = "1.31"
  type    = string
}

resource "upcloud_network" "main" {
  name = "${var.basename}net"
  zone = var.zone
  ip_network {
    address = "172.23.37.0/24"
    dhcp    = true
    family  = "IPv4"
  }
  # UpCloud Kubernetes Service will add a router to this network to ensure cluster networking is working as intended.
  lifecycle {
    ignore_changes = [router]
  }
}

resource "upcloud_kubernetes_cluster" "main" {
  control_plane_ip_filter = []
  fetch_kubeconfig        = true
  name                    = "${var.basename}cluster"
  network                 = upcloud_network.main.id
  storage_encryption      = "none"
  version                 = var.ver
  zone                    = var.zone
}

resource "upcloud_kubernetes_node_group" "g1" {
  cluster       = upcloud_kubernetes_cluster.main.id
  anti_affinity = true
  # scale node count down
  node_count = 1
  labels = {
    env       = "dev"
    managedBy = "tf"
  }
  name_prefix = "small"
  plan        = "2xCPU-4GB"
  ssh_keys    = ["ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIO3fnjc8UrsYDNU8365mL3lnOPQJg18V42Lt8U/8Sm+r testt_test"]
  taint {
    effect = "NoExecute"
    key    = "taintKey"
    value  = "taintValue"
  }
  kubelet_args {
    key   = "log-flush-frequency"
    value = "5s"
  }
}

resource "upcloud_kubernetes_node_group" "g2" {
  cluster = upcloud_kubernetes_cluster.main.id
  # scale node count up
  node_count = 2
  labels = {
    env                                                       = "qa"
    managedBy                                                 = "tf"
    "node.kubernetes.io/exclude-from-external-load-balancers" = ""
  }
  name = "medium"
  plan = "2xCPU-4GB"
  ssh_keys = [
    "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIO3fnjc8UrsYDNU8365mL3lnOPQJg18V42Lt8U/8Sm+r testt_test"
  ]
  utility_network_access = false
  node_updates {
    schedule_dow  = "daily"
    schedule_time = "06:00"
  }
}

resource "upcloud_kubernetes_node_group" "g3" {
  cluster    = upcloud_kubernetes_cluster.main.id
  node_count = 1
  name       = "encrypted-custom"
  plan       = "custom"
  custom_plan {
    cores        = 1
    memory       = 2048
    storage_size = 25
  }
  storage_encryption = "data-at-rest"
}

resource "upcloud_kubernetes_node_group" "g4" {
  cluster    = upcloud_kubernetes_cluster.main.id
  node_count = 1
  name       = "cn-50g-storage"
  plan       = "CLOUDNATIVE-4xCPU-8GB"
  cloud_native_plan {
    storage_size = 50
    storage_tier = "standard"
  }
}

# g5, g6 and g7 test modifying, adding and removing the node_updates block
resource "upcloud_kubernetes_node_group" "g5" {
  cluster     = upcloud_kubernetes_cluster.main.id
  node_count  = 0
  name_prefix = "updates-modify"
  plan        = "2xCPU-4GB"
  node_updates {
    kubernetes_patches = true
    schedule_dow       = "Sunday"
    schedule_time      = "04:30"
  }
  lifecycle {
    create_before_destroy = true
  }
}

resource "upcloud_kubernetes_node_group" "g6" {
  cluster    = upcloud_kubernetes_cluster.main.id
  node_count = 0
  name       = "updates-add"
  plan       = "2xCPU-4GB"
  node_updates {
    schedule_dow  = "Saturday"
    schedule_time = "12:00"
  }
}

resource "upcloud_kubernetes_node_group" "g7" {
  cluster    = upcloud_kubernetes_cluster.main.id
  node_count = 0
  name       = "updates-remove"
  plan       = "2xCPU-4GB"
}

data "upcloud_kubernetes_cluster" "main" {
  id = upcloud_kubernetes_cluster.main.id
}
