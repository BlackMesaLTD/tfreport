removed {
  from = module.flow_logs
  lifecycle {
    destroy = false
  }
}

moved {
  from = module.vm["app-01"]
  to   = module.vm["vm-app-01"]
}

moved {
  from = module.vm["app-02"]
  to   = module.vm["vm-app-02"]
}

moved {
  from = module.vm["web-01"]
  to   = module.vm["vm-web-01"]
}

import {
  to = module.peering["hub-b"].terraform_data.spoke_to_hub
  id = "peering-spoke-to-hub-b"
}

import {
  to = module.peering["hub-b"].terraform_data.hub_to_spoke
  id = "peering-hub-b-to-spoke"
}

resource "terraform_data" "network_ddos_protection_plan" {}

import {
  to = terraform_data.network_ddos_protection_plan
  id = "ddos-plan-1"
}
