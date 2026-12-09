# Scenario 5 — housekeeping: Terraform-only changes on a nested estate.
#   forget  module.flow_logs (removed {}, destroy = false) — handed to a
#           central stack, the flow logs stay in Azure
#   move    module.vm keys renamed to the naming standard (moved {}),
#           including the nested public IP; Azure names are kept
#   import  module.peering["hub-b"] — peerings created by hand, adopted
#           (import + update: the config sets inputs the import lacks)
#   import  network_ddos_protection_plan at the root (pure import)
#   delete  module.bootstrap.storage_policy — no longer wanted
storage_policy = false

hubs = ["hub-a", "hub-b"]

vms = {
  "vm-app-01" = { name = "app-01", subnet = "app", data_disk_gb = 64 }
  "vm-app-02" = { name = "app-02", subnet = "app" }
  "vm-web-01" = { name = "web-01", subnet = "web", public_ip = true }
}
