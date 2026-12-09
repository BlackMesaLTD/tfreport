variable "vnet_id" {}

resource "terraform_data" "peering" {
  input = var.vnet_id
}
