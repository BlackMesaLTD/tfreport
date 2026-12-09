# Base only: NSG flow logs managed here until they move to a central stack.
module "flow_logs" {
  source  = "./modules/flow_log"
  nsg_ids = module.vnet.nsg_ids
}
