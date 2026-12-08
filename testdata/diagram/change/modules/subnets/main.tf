variable "vnet_id" {}
variable "cidrs" {}

resource "terraform_data" "subnet" {
  count = length(var.cidrs)
  input = { vnet = var.vnet_id, cidr = var.cidrs[count.index] }
}

output "ids" { value = terraform_data.subnet[*].id }
