variable "name" {}
variable "subnet_id" {}
variable "resource_group" {}
variable "public_ip" {}
variable "data_disk_gb" {}

module "public_ip" {
  source = "../public_ip"
  count  = var.public_ip ? 1 : 0
  name   = "pip-${var.name}"
}

# Moving a NIC to a new subnet replaces it, and the VM with it.
resource "terraform_data" "network_interface" {
  triggers_replace = var.subnet_id
  input            = { public_ip = try(module.public_ip[0].id, null) }
}

resource "terraform_data" "linux_virtual_machine" {
  triggers_replace = terraform_data.network_interface.id
  input            = { name = var.name, resource_group = var.resource_group.name, size = "Standard_D2s_v5" }
}

resource "terraform_data" "managed_disk" {
  count = var.data_disk_gb > 0 ? 1 : 0
  input = { size_gb = var.data_disk_gb }
}

resource "terraform_data" "virtual_machine_data_disk_attachment" {
  count            = var.data_disk_gb > 0 ? 1 : 0
  triggers_replace = [terraform_data.linux_virtual_machine.id, terraform_data.managed_disk[0].id]
}
