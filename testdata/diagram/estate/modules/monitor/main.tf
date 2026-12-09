variable "name" {}
variable "vnet_id" {}

resource "terraform_data" "log_analytics_workspace" {
  input = { name = var.name, retention_days = 30 }
}

resource "terraform_data" "monitor_diagnostic_setting" {
  input = { target = var.vnet_id, workspace = terraform_data.log_analytics_workspace.id }
}

output "workspace_id" { value = terraform_data.log_analytics_workspace.id }
