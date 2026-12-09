# Scenario 1 — one NSG rule changes; the rest of the estate is untouched.
# The app subnet's HTTPS rule widens its source range:
#   update  module.vnet.module.nsg["app"].extra["https"]
nsg_rules = {
  app  = { https = { priority = 200, port = "443", source = "10.0.0.0/8" } }
  data = { sql = { priority = 200, port = "1433", source = "10.0.0.0/26" } }
  web  = { http = { priority = 200, port = "80", source = "Internet" } }
}
