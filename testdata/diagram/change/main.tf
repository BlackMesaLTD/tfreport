# Diagram fixture — CHANGE. Planned against the state from `base/`.
# Each change type is exercised once:
#   create   module.vnet.module.subnets  — third subnet
#   update   module.nsg[*].nsg           — revision v1 → v2
#   delete   module.nsg[*].assoc         — with_assoc true → false
#   replace  module.vnet.gateway         — triggers_replace sku change
#   move     module.bootstrap            — resource rg → resource_group
#   move     module.spoke_old → module.spoke["app"] (whole module)
#   forget   module.legacy               — removed {} with destroy = false
#   import   terraform_data.imported_rt  — import {} block, nothing else changes
#   import+update terraform_data.imported_dns — import {} block, input differs
#   read     data.terraform_remote_state.shared (deferred: depends on module.vnet)
#   no-op    root_marker, module.monitor (input from module.vnet, depends_on
#            module.nsg), module.spare (count = 0 — configured, no resources)

resource "terraform_data" "root_marker" {
  input = "fixture"
}

module "bootstrap" {
  source = "./modules/bootstrap"
  name   = "rg-net"
}

module "vnet" {
  source      = "./modules/vnet"
  rg_name     = module.bootstrap.rg_name
  cidrs       = ["10.0.0.0/24", "10.0.1.0/24", "10.0.2.0/24"]
  gateway_sku = "standard"
}

module "nsg" {
  source     = "./modules/nsg"
  for_each   = toset(["app", "data"])
  name       = each.key
  subnet_id  = module.vnet.subnet_ids[0]
  revision   = "v2"
  with_assoc = false
}

module "spoke" {
  source   = "./modules/spoke"
  for_each = toset(["app"])
  vnet_id  = module.vnet.vnet_id
}

moved {
  from = module.spoke_old
  to   = module.spoke["app"]
}

removed {
  from = module.legacy
  lifecycle {
    destroy = false
  }
}

module "monitor" {
  source     = "./modules/monitor"
  vnet_id    = module.vnet.vnet_id
  depends_on = [module.nsg]
}

module "spare" {
  source = "./modules/spare"
  count  = 0
}

resource "terraform_data" "imported_dns" {
  input = "dns-zone"
}

import {
  to = terraform_data.imported_dns
  id = "dns-zone-1"
}

resource "terraform_data" "imported_rt" {}

import {
  to = terraform_data.imported_rt
  id = "route-table-1"
}

data "terraform_remote_state" "shared" {
  backend    = "local"
  config     = { path = "${path.module}/shared-state.json" }
  depends_on = [module.vnet]
}
