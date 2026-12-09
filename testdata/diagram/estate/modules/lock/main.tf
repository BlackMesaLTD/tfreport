variable "scope" {}

resource "terraform_data" "management_lock" {
  input = { scope = var.scope, level = "CanNotDelete" }
}
