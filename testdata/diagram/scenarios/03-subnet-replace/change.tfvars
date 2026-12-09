# Scenario 3 — a subnet is renamed, which Azure can only do by recreating
# it. The replacement runs down to every VM attached to it:
#   replace module.vnet.subnet["app"]
#   replace module.vnet.module.nsg["app"] (named after the subnet) + its rules
#   replace module.vnet.*_association["app"]
#   replace module.vm["app-01" | "app-02"]: NIC → VM → data disk attachment
subnets = {
  app  = { name = "snet-application", prefix = "10.0.0.0/26" }
  data = { name = "snet-data", prefix = "10.0.1.0/26" }
  web  = { name = "snet-web", prefix = "10.0.2.0/26", custom_route_table = true }
}
