variable "name" {}

resource "terraform_data" "resource_group" {
  input = var.name
}

moved {
  from = terraform_data.rg
  to   = terraform_data.resource_group
}

output "rg_name" { value = terraform_data.resource_group.output }
