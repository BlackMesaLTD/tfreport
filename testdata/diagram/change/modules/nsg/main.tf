variable "name" {}
variable "subnet_id" {}
variable "revision" {}
variable "with_assoc" {}

resource "terraform_data" "nsg" {
  input = "${var.name}-${var.revision}"
}

resource "terraform_data" "assoc" {
  count = var.with_assoc ? 1 : 0
  input = { nsg = terraform_data.nsg.id, subnet = var.subnet_id }
}
