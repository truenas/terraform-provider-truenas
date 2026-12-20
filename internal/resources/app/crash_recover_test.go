// Copyright TrueNAS 2026
// SPDX-License-Identifier: MPL-2.0

package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/truenas/terraform-provider-truenas/internal/acctest"
)

// testAccAppCrashThenRecoverConfig is the compose from #79: the container
// exits with an error for `window` seconds after the marker file first
// appears, so its restart policy restarts it and TrueNAS reports the app
// CRASHED, then it stays up. A new marker name restarts the window.
func testAccAppCrashThenRecoverConfig(name, marker string, window int) string {
	return acctest.ProviderConfig() + fmt.Sprintf(`
resource "truenas_app" "test" {
  name       = %[1]q
  custom_app = true
  running    = true

  custom_compose_config_string = <<-YAML
    services:
      repro:
        image: busybox:1.37.0
        restart: unless-stopped
        command:
          - sh
          - -c
          - |
            if [ ! -f /marker/%[2]s ]; then
              date +%%s > /marker/%[2]s
            fi
            if [ "$$(($$(date +%%s) - $$(cat /marker/%[2]s)))" -lt %[3]d ]; then
              exit 1
            fi
            sleep 86400
        volumes:
          - marker:/marker
    volumes:
      marker:
  YAML
}
`, name, marker, window)
}

// watchAppStates polls the app's state every two seconds until stop is
// closed and returns the distinct states seen, in order, so the test log
// shows whether the CRASHED window was really crossed.
func watchAppStates(name string, stop <-chan struct{}) <-chan []string {
	out := make(chan []string, 1)
	go func() {
		var seen []string
		for {
			raw, err := acctest.Client().CallRead(context.Background(), "app.query", [][]any{{"name", "=", name}})
			if err == nil {
				var rows []struct {
					State string `json:"state"`
				}
				if json.Unmarshal(raw, &rows) == nil && len(rows) == 1 {
					if n := len(seen); n == 0 || seen[n-1] != rows[0].State {
						seen = append(seen, rows[0].State)
					}
				}
			}
			select {
			case <-stop:
				out <- seen
				return
			case <-time.After(2 * time.Second):
			}
		}
	}()
	return out
}

// TestAccApp_crashThenRecover (#79): an app whose container fails during
// startup and recovers through its restart policy must not fail create or
// update with "inconsistent result": the read-back waits through CRASHED
// while running = true and ends RUNNING. Gated behind TRUENAS_APPS=1.
func TestAccApp_crashThenRecover(t *testing.T) {
	acctest.AppsCheck(t)
	name := "tfacccrash" + strings.ReplaceAll(acctest.RandName(""), "-", "")
	const window = 60
	first := testAccAppCrashThenRecoverConfig(name, "start1", window)
	second := testAccAppCrashThenRecoverConfig(name, "start2", window)
	stop := make(chan struct{})
	states := watchAppStates(name, stop)
	running := resource.ComposeTestCheckFunc(
		resource.TestCheckResourceAttr("truenas_app.test", "running", "true"),
		resource.TestCheckResourceAttr("truenas_app.test", "state", "RUNNING"),
	)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckAppDestroyed(name),
		Steps: []resource.TestStep{
			{Config: first, Check: running},
			{Config: first, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
			{
				Config: second,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("truenas_app.test", plancheck.ResourceActionUpdate),
				}},
				Check: running,
			},
			{Config: second, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
			appCleanupStep(t, name, ""),
		},
	})
	close(stop)
	t.Logf("app states seen during the test: %v", <-states)
}
