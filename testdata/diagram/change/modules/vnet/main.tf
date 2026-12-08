variable "rg_name" {}
variable "cidrs" {}
variable "gateway_sku" {}

resource "terraform_data" "vnet" {
  input = { rg = var.rg_name, name = "vnet-hub" }
}

resource "terraform_data" "gateway" {
  triggers_replace = var.gateway_sku
  input            = { vnet = terraform_data.vnet.id, sku = var.gateway_sku }
}

module "subnets" {
  source  = "../subnets"
  vnet_id = terraform_data.vnet.id
  cidrs   = var.cidrs
}

output "vnet_id" { value = terraform_data.vnet.id }
output "subnet_ids" { value = module.subnets.ids }
