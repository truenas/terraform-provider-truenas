// Copyright TrueNAS 2026
// SPDX-License-Identifier: MPL-2.0

package failover_become_passive_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
	"github.com/truenas/terraform-provider-truenas/internal/acctest"
)

// haRead returns failover.status, failover.node and failover.disabled.reasons
// from the connected node, retrying for up to a minute while the virtual IP
// moves between controllers.
func haRead(t *testing.T) (status, node string, reasons []string) {
	t.Helper()
	deadline := time.Now().Add(time.Minute)
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		raw, err := acctest.Client().CallRead(ctx, "failover.status")
		if err == nil {
			_ = json.Unmarshal(raw, &status)
			if raw, err = acctest.Client().CallRead(ctx, "failover.node"); err == nil {
				_ = json.Unmarshal(raw, &node)
				if raw, err = acctest.Client().CallRead(ctx, "failover.disabled.reasons"); err == nil {
					_ = json.Unmarshal(raw, &reasons)
				}
			}
		}
		cancel()
		if err == nil {
			return status, node, reasons
		}
		if time.Now().After(deadline) {
			t.Fatalf("failover state unreadable: %v", err)
		}
		time.Sleep(5 * time.Second)
	}
}

// TestAccFailoverBecomePassive_controlledFailover performs a real failover of
// the HA pair: the action reboots the active controller, the standby takes
// over, and the rebooted node returns as BACKUP. Gated by acctest.HACheck
// (TRUENAS_HA=1 plus the allowed-endpoint guard, live failover.licensed) and
// acctest.DisruptiveCheck (TRUENAS_DISRUPTIVE=1): every service on the pair
// is interrupted for the takeover (a few minutes on the X10 pair at
// 192.168.1.100). The provider must be connected through the pair's virtual
// IP so the second step reaches the new MASTER. Needs Terraform 1.14 for
// lifecycle actions.
//
// Run twice to bring the pair back to the controller it started on.
func TestAccFailoverBecomePassive_controlledFailover(t *testing.T) {
	acctest.HACheck(t)
	acctest.DisruptiveCheck(t)

	beforeStatus, beforeNode, beforeReasons := haRead(t)
	if beforeStatus != "MASTER" {
		t.Fatalf("connected node %s is %s, not MASTER: connect through the virtual IP", beforeNode, beforeStatus)
	}
	if len(beforeReasons) > 0 {
		t.Fatalf("failover.disabled.reasons is %v on node %s; the pair is not ready to fail over", beforeReasons, beforeNode)
	}
	t.Logf("before: node %s is MASTER", beforeNode)
	start := time.Now()

	config := acctest.ProviderConfig() + `
action "truenas_failover_become_passive" "fo" {
  config {
    timeout       = 900
    wait_for_peer = true
  }
}

resource "terraform_data" "trigger" {
  input = "failover-1"

  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.truenas_failover_become_passive.fo]
    }
  }
}
`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_14_0)},
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: func(*terraform.State) error {
					status, node, reasons := haRead(t)
					t.Logf("after %s: node %s is %s, reasons %v", time.Since(start).Round(time.Second), node, status, reasons)
					if status != "MASTER" {
						return fmt.Errorf("connected node %s is %s after the action, want MASTER", node, status)
					}
					if node == beforeNode {
						return fmt.Errorf("node %s is still MASTER: the action returned without a takeover", node)
					}
					if len(reasons) > 0 {
						return fmt.Errorf("failover.disabled.reasons after takeover: %v", reasons)
					}
					ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
					defer cancel()
					raw, err := acctest.Client().CallRead(ctx, "failover.call_remote", "failover.status")
					if err != nil {
						return fmt.Errorf("peer %s unreachable after the action returned with wait_for_peer: %w", beforeNode, err)
					}
					var peer string
					_ = json.Unmarshal(raw, &peer)
					if peer != "BACKUP" {
						return fmt.Errorf("peer %s reports %s, want BACKUP", beforeNode, peer)
					}
					return nil
				},
			},
			// A second apply of the same configuration triggers nothing (the
			// action fires after_create only) and the data source reads the
			// new MASTER through the virtual IP.
			{
				Config: config + `
data "truenas_failover_config" "after" {}
`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.truenas_failover_config.after", "status", "MASTER"),
					func(s *terraform.State) error {
						rs := s.RootModule().Resources["data.truenas_failover_config.after"]
						if rs == nil {
							return fmt.Errorf("data source missing from state")
						}
						if got := rs.Primary.Attributes["node"]; got == beforeNode {
							return fmt.Errorf("data source still reports node %s as MASTER", got)
						}
						return nil
					},
				),
			},
		},
	})
}
