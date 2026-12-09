variable "hub" {}
variable "spoke" {}

resource "terraform_data" "spoke_to_hub" {
  input = { from = var.spoke.id, to = var.hub, use_remote_gateways = true }
}

resource "terraform_data" "hub_to_spoke" {
  input = { from = var.hub, to = var.spoke.id, allow_gateway_transit = true }
}
