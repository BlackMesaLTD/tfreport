variable "name" {}
variable "resource_group" {}
variable "routes" {}

resource "terraform_data" "route_table" {
  input = { name = var.name, resource_group = var.resource_group.name }
}

resource "terraform_data" "route" {
  for_each = var.routes
  input    = { route_table = terraform_data.route_table.id, prefix = each.value.prefix, next_hop = each.value.next_hop }
}

output "id" { value = terraform_data.route_table.id }
