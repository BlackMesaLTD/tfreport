# Diagram scenario estate — a spoke landing zone, nested the way real
# consumer stacks are (bootstrap → resource groups → locks, vnet → per-subnet
# NSGs → rules, VMs → public IPs). terraform_data only: no provider, no
# credentials. Every terraform_data resource is named after the azurerm type
# it stands for; scripts/gen-diagram-scenarios.py relabels them.
#
# The variable defaults ARE the baseline estate. Each scenario under
# ../scenarios/ applies the baseline (plus optional base.tfvars / base/*.tf),
# then plans change.tfvars (plus optional change/*.tf) against that state.

module "bootstrap" {
  source               = "./modules/bootstrap"
  name                 = var.name
  storage_policy       = var.storage_policy
  default_routes       = var.default_routes
  resource_group_roles = var.resource_group_roles
}

module "rt_custom" {
  source         = "./modules/route_table"
  name           = "rt-${var.name}-custom"
  resource_group = module.bootstrap.rg["main"]
  routes         = var.custom_routes
}

module "vnet" {
  source        = "./modules/virtual_network"
  name          = "vnet-${var.name}"
  address_space = var.address_space
  bootstrap     = module.bootstrap
  subnets = {
    for k, s in var.subnets : k => merge(s, {
      route_table_id = s.custom_route_table ? module.rt_custom.id : module.bootstrap.rt.id
      rules          = lookup(var.nsg_rules, k, {})
    })
  }
}

module "peering" {
  source   = "./modules/peering"
  for_each = var.hubs
  hub      = each.key
  spoke    = module.vnet.peering
}

module "vm" {
  source         = "./modules/virtual_machine"
  for_each       = var.vms
  name           = coalesce(each.value.name, each.key)
  subnet_id      = module.vnet.subnet_ids[each.value.subnet]
  resource_group = module.bootstrap.rg["main"]
  public_ip      = each.value.public_ip
  data_disk_gb   = each.value.data_disk_gb
}

module "monitor" {
  source  = "./modules/monitor"
  name    = "law-${var.name}"
  vnet_id = module.vnet.vnet_id
}
