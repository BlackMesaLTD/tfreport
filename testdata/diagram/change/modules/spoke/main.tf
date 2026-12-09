variable "vnet_id" {}

resource "terraform_data" "vnet" {
  input = { hub = var.vnet_id, name = "vnet-spoke" }
}

resource "terraform_data" "subnet" {
  input = { vnet = terraform_data.vnet.id }
}
