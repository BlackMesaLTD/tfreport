variable "name" {}

resource "terraform_data" "public_ip" {
  input = { name = var.name, sku = "Standard" }
}

output "id" { value = terraform_data.public_ip.id }
