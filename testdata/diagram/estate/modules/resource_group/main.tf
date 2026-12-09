variable "name" {}
variable "roles" {}

resource "terraform_data" "resource_group" {
  input = { name = var.name, location = "westeurope" }
}

module "lock" {
  source = "../lock"
  scope  = terraform_data.resource_group.id
}

resource "terraform_data" "role_assignment" {
  for_each = var.roles
  input    = { scope = terraform_data.resource_group.id, principal = each.key, role = each.value }
}

output "id" { value = terraform_data.resource_group.id }
output "name" { value = var.name }
