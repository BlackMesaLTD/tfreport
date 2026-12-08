variable "name" {}

resource "terraform_data" "rg" {
  input = var.name
}

output "rg_name" { value = terraform_data.rg.output }
