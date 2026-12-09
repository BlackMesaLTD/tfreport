# Scenario 2 — a subnet grows in place, and every NSG rule built from its
# prefix follows:
#   update  module.vnet.subnet["app"]                     /26 → /25
#   update  module.vnet.module.nsg["app"] — every rule (intra, inter,
#           extra) whose destination is the app prefix
#   update  module.vnet.module.nsg["data" | "web"].inter["app"]  sibling prefix
# Subnet IDs are unchanged, so associations and VMs are not touched.
subnets = {
  app  = { name = "snet-app", prefix = "10.0.0.0/25" }
  data = { name = "snet-data", prefix = "10.0.1.0/26" }
  web  = { name = "snet-web", prefix = "10.0.2.0/26", custom_route_table = true }
}
