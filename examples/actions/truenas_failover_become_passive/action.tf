# Controlled failover of an Enterprise HA pair (Terraform 1.14+). Connect the
# provider through the pair's virtual IP: the active controller reboots to
# hand over, the standby takes the pools and the IPs, and the action returns
# once the new MASTER is stable and (by default) the rebooted controller is
# back as BACKUP. Every service on the pair is interrupted for the takeover.
action "truenas_failover_become_passive" "maintenance" {
  config {
    timeout       = 900
    wait_for_peer = true
  }
}

# Trigger it from a resource change, for example before controller maintenance.
resource "terraform_data" "failover" {
  input = var.failover_round

  lifecycle {
    action_trigger {
      events  = [after_create, after_update]
      actions = [action.truenas_failover_become_passive.maintenance]
    }
  }
}
