variable "name" {}
variable "resource_group" {}
variable "address_prefix" {}
variable "sibling_prefixes" {}
variable "rules" {}

resource "terraform_data" "network_security_group" {
  triggers_replace = var.name
  input            = { resource_group = var.resource_group.name }
}

# Traffic within the subnet.
resource "terraform_data" "intra" {
  triggers_replace = terraform_data.network_security_group.id
  input            = { priority = 100, source = var.address_prefix, destination = var.address_prefix }
}

# Traffic from each sibling subnet.
resource "terraform_data" "inter" {
  for_each         = var.sibling_prefixes
  triggers_replace = terraform_data.network_security_group.id
  input            = { priority = 110, source = each.value, destination = var.address_prefix }
}

resource "terraform_data" "extra" {
  for_each         = var.rules
  triggers_replace = terraform_data.network_security_group.id
  input            = merge(each.value, { destination = var.address_prefix })
}

output "id" { value = terraform_data.network_security_group.id }
