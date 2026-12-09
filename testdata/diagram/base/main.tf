# Diagram fixture — BASE state. scripts/gen-diagram-fixture.sh applies this,
# then plans the `change/` tree against the resulting state.
# terraform_data / terraform_remote_state only: no provider, no credentials.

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
  cidrs       = ["10.0.0.0/24", "10.0.1.0/24"]
  gateway_sku = "basic"
}

module "nsg" {
  source     = "./modules/nsg"
  for_each   = toset(["app", "data"])
  name       = each.key
  subnet_id  = module.vnet.subnet_ids[0]
  revision   = "v1"
  with_assoc = true
}

module "spoke_old" {
  source  = "./modules/spoke"
  vnet_id = module.vnet.vnet_id
}

module "legacy" {
  source     = "./modules/legacy"
  vnet_id    = module.vnet.vnet_id
  depends_on = [module.nsg]
}

module "monitor" {
  source  = "./modules/monitor"
  vnet_id = module.vnet.vnet_id
}

module "spare" {
  source = "./modules/spare"
  count  = 0
}

data "terraform_remote_state" "shared" {
  backend    = "local"
  config     = { path = "${path.module}/shared-state.json" }
  depends_on = [module.vnet]
}
