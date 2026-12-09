# Scenario 4 — onboarding a database workload: almost everything is new,
# and the existing NSGs learn about the new sibling subnet.
#   create  module.vnet.subnet["db"], its NSG (5 rules), associations
#   create  module.vm["db-01"] with a data disk
#   create  module.peering["hub-b"] — a second hub
#   create  module.rt_custom.route["backup"]
#   create  module.vnet.module.nsg["app" | "data" | "web"].inter["db"]
subnets = {
  app  = { name = "snet-app", prefix = "10.0.0.0/26" }
  data = { name = "snet-data", prefix = "10.0.1.0/26" }
  web  = { name = "snet-web", prefix = "10.0.2.0/26", custom_route_table = true }
  db   = { name = "snet-db", prefix = "10.0.3.0/26", custom_route_table = true }
}

nsg_rules = {
  app  = { https = { priority = 200, port = "443", source = "10.10.0.0/16" } }
  data = { sql = { priority = 200, port = "1433", source = "10.0.0.0/26" } }
  web  = { http = { priority = 200, port = "80", source = "Internet" } }
  db = {
    sql-app   = { priority = 200, port = "1433", source = "10.0.0.0/26" }
    sql-admin = { priority = 210, port = "1433", source = "10.10.0.0/16" }
    rdp-admin = { priority = 220, port = "3389", source = "10.10.0.0/16" }
    backup    = { priority = 230, port = "445", source = "10.20.0.0/24" }
  }
}

hubs = ["hub-a", "hub-b"]

custom_routes = {
  "on-prem" = { prefix = "192.168.0.0/16", next_hop = "10.255.0.4" }
  "backup"  = { prefix = "10.20.0.0/24", next_hop = "10.255.0.4" }
}

vms = {
  "app-01" = { subnet = "app", data_disk_gb = 64 }
  "app-02" = { subnet = "app" }
  "web-01" = { subnet = "web", public_ip = true }
  "db-01"  = { subnet = "db", data_disk_gb = 256 }
}
