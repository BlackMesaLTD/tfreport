variable "vnet_id" {}

resource "terraform_data" "workspace" {
  input = { watches = var.vnet_id }
}
