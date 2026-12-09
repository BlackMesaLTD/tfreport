variable "name" {
  type    = string
  default = "spoke1"
}

variable "address_space" {
  type    = list(string)
  default = ["10.0.0.0/22"]
}

variable "storage_policy" {
  type    = bool
  default = true
}

variable "resource_group_roles" {
  type    = map(string)
  default = { "net-ops" = "Network Contributor" }
}

variable "default_routes" {
  type = map(object({ prefix = string, next_hop = string }))
  default = {
    "default" = { prefix = "0.0.0.0/0", next_hop = "10.255.0.4" }
  }
}

variable "custom_routes" {
  type = map(object({ prefix = string, next_hop = string }))
  default = {
    "on-prem" = { prefix = "192.168.0.0/16", next_hop = "10.255.0.4" }
  }
}

variable "subnets" {
  type = map(object({
    name               = string
    prefix             = string
    custom_route_table = optional(bool, false)
  }))
  default = {
    app  = { name = "snet-app", prefix = "10.0.0.0/26" }
    data = { name = "snet-data", prefix = "10.0.1.0/26" }
    web  = { name = "snet-web", prefix = "10.0.2.0/26", custom_route_table = true }
  }
}

variable "nsg_rules" {
  description = "Extra NSG rules per subnet key, on top of the intra/inter rules every NSG gets."
  type        = map(map(object({ priority = number, port = string, source = string })))
  default = {
    app  = { https = { priority = 200, port = "443", source = "10.10.0.0/16" } }
    data = { sql = { priority = 200, port = "1433", source = "10.0.0.0/26" } }
    web  = { http = { priority = 200, port = "80", source = "Internet" } }
  }
}

variable "hubs" {
  type    = set(string)
  default = ["hub-a"]
}

variable "vms" {
  description = "VMs by key; name defaults to the key (set it to keep the Azure name when renaming a key)."
  type = map(object({
    name         = optional(string)
    subnet       = string
    public_ip    = optional(bool, false)
    data_disk_gb = optional(number, 0)
  }))
  default = {
    "app-01" = { subnet = "app", data_disk_gb = 64 }
    "app-02" = { subnet = "app" }
    "web-01" = { subnet = "web", public_ip = true }
  }
}
