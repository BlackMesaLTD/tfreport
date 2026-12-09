variable "nsg_ids" {}

resource "terraform_data" "network_watcher_flow_log" {
  for_each = var.nsg_ids
  input    = { nsg = each.value, retention_days = 7 }
}
