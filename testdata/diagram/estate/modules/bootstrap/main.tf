variable "name" {}
variable "storage_policy" {}
variable "default_routes" {}
variable "resource_group_roles" {}

module "rg" {
  source   = "../resource_group"
  for_each = toset(["main", "nsg"])
  name     = "rg-${var.name}-${each.key}"
  roles    = each.key == "main" ? var.resource_group_roles : {}
}

module "default_rt" {
  source         = "../route_table"
  name           = "rt-${var.name}-default"
  resource_group = module.rg["main"]
  routes         = var.default_routes
}

module "storage_policy" {
  source         = "../storage_policy"
  count          = var.storage_policy ? 1 : 0
  resource_group = module.rg["main"]
}

output "rg" { value = module.rg }
output "rt" { value = module.default_rt }
