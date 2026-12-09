variable "name" {}
variable "address_space" {}
variable "bootstrap" {}
variable "subnets" {}

resource "terraform_data" "virtual_network" {
  input = { name = var.name, address_space = var.address_space, resource_group = var.bootstrap.rg["main"].name }
}

# A subnet's name forces a new subnet; its prefix changes in place.
resource "terraform_data" "subnet" {
  for_each         = var.subnets
  triggers_replace = { name = each.value.name, vnet = terraform_data.virtual_network.id }
  input            = { prefix = each.value.prefix }
}

module "nsg" {
  source           = "../network_security_group"
  for_each         = var.subnets
  name             = "nsg-${each.value.name}"
  resource_group   = var.bootstrap.rg["nsg"]
  address_prefix   = each.value.prefix
  sibling_prefixes = { for k, s in var.subnets : k => s.prefix if k != each.key }
  rules            = each.value.rules
}

resource "terraform_data" "subnet_network_security_group_association" {
  for_each         = var.subnets
  triggers_replace = [terraform_data.subnet[each.key].id, module.nsg[each.key].id]
}

resource "terraform_data" "subnet_route_table_association" {
  for_each         = var.subnets
  triggers_replace = [terraform_data.subnet[each.key].id]
  input            = { route_table = each.value.route_table_id }
}

output "vnet_id" { value = terraform_data.virtual_network.id }
output "subnet_ids" { value = { for k, s in terraform_data.subnet : k => s.id } }
output "nsg_ids" { value = { for k, n in module.nsg : k => n.id } }
output "peering" { value = { id = terraform_data.virtual_network.id, name = var.name } }
