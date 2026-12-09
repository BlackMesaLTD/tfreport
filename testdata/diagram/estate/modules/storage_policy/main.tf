variable "resource_group" {}

resource "terraform_data" "subnet_service_endpoint_storage_policy" {
  input = { resource_group = var.resource_group.name, scope = "own-subscription" }
}

output "id" { value = terraform_data.subnet_service_endpoint_storage_policy.id }
