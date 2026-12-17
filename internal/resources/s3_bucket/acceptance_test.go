// Copyright TrueNAS 2026
// SPDX-License-Identifier: MPL-2.0

package s3_bucket_test

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/truenas/terraform-provider-truenas/internal/acctest"
	"github.com/truenas/terraform-provider-truenas/internal/resources/s3_config"
)

// s3Check skips when the connected release has no S3 API (sharing.s3 exists
// from TrueNAS 27.0).
func s3Check(t *testing.T) {
	t.Helper()
	acctest.PreCheck(t)
	if _, err := acctest.Client().CallRead(context.Background(), "s3.config"); err != nil {
		if s3_config.IsUnavailable(err) {
			t.Skip("s3.config does not exist on this box: the S3 API requires TrueNAS 27.0 or later")
		}
		t.Fatalf("s3.config: %v", err)
	}
}

// s3LicensedCheck additionally skips unless the box's license carries the
// S3_VERSIONING and S3_AUDIT features: bucket versioning, object lock and
// per-bucket audit are refused outright without them ("This system's license
// does not include the S3 object versioning feature"), on unlicensed boxes
// (.68, .70) and on an Enterprise license that lacks the two features (the
// X10 pair's first license). The feature names come from system.license.
func s3LicensedCheck(t *testing.T) {
	t.Helper()
	s3Check(t)
	raw, err := acctest.Client().CallRead(context.Background(), "system.license")
	if err != nil {
		t.Fatalf("system.license: %v", err)
	}
	var lic struct {
		Features []string `json:"features"`
	}
	if string(raw) == "null" || json.Unmarshal(raw, &lic) != nil {
		t.Skip("box has no TrueNAS license: bucket versioning, object lock and audit need the S3_VERSIONING and S3_AUDIT features")
	}
	have := map[string]bool{}
	for _, f := range lic.Features {
		have[f] = true
	}
	var missing []string
	for _, f := range []string{"S3_VERSIONING", "S3_AUDIT"} {
		if !have[f] {
			missing = append(missing, f)
		}
	}
	if len(missing) > 0 {
		t.Skipf("license lacks %v: bucket versioning, object lock and audit are refused without them", missing)
	}
}

// cleanupBucketDataset deregisters whatever bucket still sits on dataset ds
// and destroys the dataset when the test ends: a BUCKET-layout bucket's
// dataset is created by TrueNAS and outlives the resource by design.
func cleanupBucketDataset(t *testing.T, ds string) {
	t.Helper()
	t.Cleanup(func() {
		ctx := context.Background()
		raw, err := acctest.RestoreCall(ctx, "sharing.s3.query", [][]any{{"dataset", "=", ds}})
		if err == nil {
			var rows []struct {
				ID int64 `json:"id"`
			}
			if json.Unmarshal(raw, &rows) == nil {
				for _, r := range rows {
					if _, err := acctest.RestoreCall(ctx, "sharing.s3.delete", r.ID); err != nil {
						t.Logf("cleanup: sharing.s3.delete %d: %v", r.ID, err)
					}
				}
			}
		}
		if _, err := acctest.RestoreCall(ctx, "pool.dataset.delete", ds, map[string]any{"recursive": true}); err != nil && !regexp.MustCompile(`does not exist|ENOENT`).MatchString(err.Error()) {
			t.Logf("cleanup: pool.dataset.delete %s: %v", ds, err)
		}
	})
}

// ownerFixture is a local, non-SMB user to own the buckets (root may not).
func ownerFixture(user string) string {
	return fmt.Sprintf(`
resource "truenas_user" "u" {
  username     = %q
  full_name    = "S3 bucket test"
  group_create = true
  password     = "Tf-Acc-S3-Passw0rd!"
  smb          = false
  shell        = "/usr/sbin/nologin"
  home         = "/var/empty"
}
`, user)
}

func bucketConfig(user, body string) string {
	return acctest.ProviderConfig() + ownerFixture(user) + fmt.Sprintf(`
resource "truenas_s3_bucket" "b" {
  owner = truenas_user.u.username
%s}
`, body)
}

func stateAttr(s *terraform.State, addr, attr string) string {
	rs, ok := s.RootModule().Resources[addr]
	if !ok {
		return ""
	}
	return rs.Primary.Attributes[attr]
}

// TestAccS3Bucket_basic: BUCKET layout on a named dataset; grants; every
// unlicensed update path (rename, enabled, ETag mode, snapshot listing
// bound, MULTIPROTOCOL and back, explicit object ownership, snapshot
// patterns); import; data source.
func TestAccS3Bucket_basic(t *testing.T) {
	s3Check(t)
	user := acctest.RandName("tfaccs3u")
	name := acctest.RandName("tfaccs3b")
	ds := acctest.TestPool() + "/" + name
	cleanupBucketDataset(t, ds)
	create := bucketConfig(user, fmt.Sprintf(`
  name    = %q
  dataset = %q

  grants = [
    { principal_type = "EVERYONE", access = "READONLY" },
    { principal_type = "USER", xid = truenas_user.u.uid, access = "READWRITE" },
  ]
`, name, ds))
	multiprotocol := bucketConfig(user, fmt.Sprintf(`
  name                  = %q
  dataset               = %q
  enabled               = false
  multipart_etag        = "COMPOSITE"
  snapshot_versions_max = 10
  permissions_model     = "MULTIPROTOCOL"

  grants = [
    { principal_type = "USER", xid = truenas_user.u.uid, access = "DENY" },
  ]
`, name+"-2", ds))
	explicitOwnership := bucketConfig(user, fmt.Sprintf(`
  name              = %q
  dataset           = %q
  object_ownership  = "BUCKET_OWNER_PREFERRED"
  snapshot_versions = ["auto-*", "manual-?"]
`, name+"-2", ds))
	var id string
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: create,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("truenas_s3_bucket.b", "id"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "name", name),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "dataset", ds),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "layout", "BUCKET"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "owner", user),
					resource.TestCheckResourceAttrSet("truenas_s3_bucket.b", "owner_uid"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "enabled", "true"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "permissions_model", "S3"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "object_ownership", "BUCKET_OWNER_ENFORCED"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "versioning", "OFF"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "object_lock", "false"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "snapshot_versions.#", "0"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "snapshot_versions_max", "64"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "multipart_etag", "MINTED"),
					resource.TestCheckNoResourceAttr("truenas_s3_bucket.b", "audit"),
					resource.TestCheckNoResourceAttr("truenas_s3_bucket.b", "audit_overflow"),
					resource.TestCheckNoResourceAttr("truenas_s3_bucket.b", "tier_type"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "locked", "false"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "grants.#", "2"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "grants.0.principal_type", "EVERYONE"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "grants.0.access", "READONLY"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "grants.0.name", ""),
					resource.TestCheckNoResourceAttr("truenas_s3_bucket.b", "grants.0.xid"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "grants.1.principal_type", "USER"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "grants.1.access", "READWRITE"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "grants.1.name", user),
					resource.TestCheckResourceAttrPair("truenas_s3_bucket.b", "grants.1.xid", "truenas_user.u", "uid"),
					func(s *terraform.State) error { id = stateAttr(s, "truenas_s3_bucket.b", "id"); return nil },
				),
			},
			{Config: create, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
			{
				Config: multiprotocol,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("truenas_s3_bucket.b", plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "name", name+"-2"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "enabled", "false"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "multipart_etag", "COMPOSITE"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "snapshot_versions_max", "10"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "permissions_model", "MULTIPROTOCOL"),
					// The server folds object ownership on a MULTIPROTOCOL bucket.
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "object_ownership", "OBJECT_WRITER"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "grants.#", "1"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "grants.0.access", "DENY"),
					func(s *terraform.State) error {
						if got := stateAttr(s, "truenas_s3_bucket.b", "id"); got != id {
							return fmt.Errorf("id changed on update: %s -> %s", id, got)
						}
						return nil
					},
				),
			},
			{Config: multiprotocol, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
			// Dropping permissions_model returns to the layout default (S3);
			// the explicit object_ownership travels with that change.
			{
				Config: explicitOwnership,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("truenas_s3_bucket.b", plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "permissions_model", "S3"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "object_ownership", "BUCKET_OWNER_PREFERRED"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "enabled", "true"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "multipart_etag", "MINTED"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "snapshot_versions_max", "64"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "snapshot_versions.#", "2"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "snapshot_versions.0", "auto-*"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "grants.#", "0"),
				),
			},
			{Config: explicitOwnership, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
			{
				Config:            explicitOwnership,
				ResourceName:      "truenas_s3_bucket.b",
				ImportState:       true,
				ImportStateVerify: true,
				// Provider-only flags, never read from the server.
				ImportStateVerifyIgnore: []string{"force_disable_versioning", "recover_existing"},
			},
			{
				Config: explicitOwnership + fmt.Sprintf(`
data "truenas_s3_bucket" "b" {
  name       = %q
  depends_on = [truenas_s3_bucket.b]
}
`, name+"-2"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.truenas_s3_bucket.b", "id", "truenas_s3_bucket.b", "id"),
					resource.TestCheckResourceAttr("data.truenas_s3_bucket.b", "dataset", ds),
					resource.TestCheckResourceAttr("data.truenas_s3_bucket.b", "owner", user),
					resource.TestCheckResourceAttr("data.truenas_s3_bucket.b", "object_ownership", "BUCKET_OWNER_PREFERRED"),
					resource.TestCheckResourceAttr("data.truenas_s3_bucket.b", "snapshot_versions.#", "2"),
				),
			},
		},
	})
}

// TestAccS3Bucket_datasetLayout: an existing dataset served read-only; the
// MULTIPROTOCOL default that comes with it; moving it to the S3 model.
func TestAccS3Bucket_datasetLayout(t *testing.T) {
	s3Check(t)
	user := acctest.RandName("tfaccs3u")
	name := acctest.RandName("tfaccs3d")
	ds := acctest.TestPool() + "/" + name
	dataset := fmt.Sprintf(`
resource "truenas_dataset" "d" {
  name = %q
}
`, ds)
	config := func(body string) string {
		return acctest.ProviderConfig() + ownerFixture(user) + dataset + fmt.Sprintf(`
resource "truenas_s3_bucket" "b" {
  name    = %q
  layout  = "DATASET"
  dataset = truenas_dataset.d.name
  owner   = truenas_user.u.username
%s}
`, name, body)
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config(""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "layout", "DATASET"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "dataset", ds),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "permissions_model", "MULTIPROTOCOL"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "object_ownership", "OBJECT_WRITER"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "grants.#", "0"),
				),
			},
			{Config: config(""), ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
			{
				Config: config("  permissions_model = \"S3\"\n"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("truenas_s3_bucket.b", plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "permissions_model", "S3"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "object_ownership", "BUCKET_OWNER_ENFORCED"),
				),
			},
			{
				Config:                  config("  permissions_model = \"S3\"\n"),
				ResourceName:            "truenas_s3_bucket.b",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"force_disable_versioning", "recover_existing"},
			},
		},
	})
}

// TestAccS3Bucket_recover: destroying the resource leaves the dataset and
// its bucket backup behind; a new resource with recover_existing = true
// registers it again (with the new name and the configured grants) instead
// of failing on the existing dataset.
func TestAccS3Bucket_recover(t *testing.T) {
	s3Check(t)
	user := acctest.RandName("tfaccs3u")
	name := acctest.RandName("tfaccs3r")
	ds := acctest.TestPool() + "/" + name
	cleanupBucketDataset(t, ds)
	create := bucketConfig(user, fmt.Sprintf("  name    = %q\n  dataset = %q\n", name, ds))
	recover := bucketConfig(user, fmt.Sprintf(`
  name             = %q
  dataset          = %q
  recover_existing = true

  grants = [
    { principal_type = "EVERYONE", access = "READONLY" },
  ]
`, name+"-rec", ds))
	var firstID string
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: create,
				Check:  func(s *terraform.State) error { firstID = stateAttr(s, "truenas_s3_bucket.b", "id"); return nil },
			},
			// Remove the bucket: deregistered, dataset still there.
			{
				Config: acctest.ProviderConfig() + ownerFixture(user),
				Check: func(*terraform.State) error {
					ctx := context.Background()
					raw, err := acctest.Client().CallRead(ctx, "pool.dataset.query", [][]any{{"id", "=", ds}})
					if err != nil {
						return err
					}
					if string(raw) == "[]" {
						return fmt.Errorf("dataset %s was destroyed with the bucket; delete must only deregister", ds)
					}
					raw, err = acctest.Client().CallRead(ctx, "sharing.s3.query", [][]any{{"dataset", "=", ds}})
					if err != nil {
						return err
					}
					if string(raw) != "[]" {
						return fmt.Errorf("bucket still registered after destroy: %s", raw)
					}
					return nil
				},
			},
			{
				Config: recover,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("truenas_s3_bucket.b", plancheck.ResourceActionCreate),
				}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "name", name+"-rec"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "dataset", ds),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "owner", user),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "grants.#", "1"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "recover_existing", "true"),
					func(s *terraform.State) error {
						if got := stateAttr(s, "truenas_s3_bucket.b", "id"); got == "" || got == firstID {
							return fmt.Errorf("recovered bucket id %q (first was %q)", got, firstID)
						}
						return nil
					},
				),
			},
			{Config: recover, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
		},
	})
}

// TestAccS3Bucket_planGuards: the plan-time refusals that need no license.
func TestAccS3Bucket_planGuards(t *testing.T) {
	s3Check(t)
	user := acctest.RandName("tfaccs3u")
	name := acctest.RandName("tfaccs3g")
	ds := acctest.TestPool() + "/" + name
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: bucketConfig(user, fmt.Sprintf(`
  name              = %q
  dataset           = %q
  permissions_model = "MULTIPROTOCOL"
  object_ownership  = "BUCKET_OWNER_ENFORCED"
`, name, ds)),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Object ownership not available on a MULTIPROTOCOL bucket`),
			},
			{
				Config:      bucketConfig(user, fmt.Sprintf("  name             = %q\n  recover_existing = true\n", name)),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`recover_existing needs a dataset`),
			},
			{
				Config: bucketConfig(user, fmt.Sprintf(`
  name             = %q
  layout           = "DATASET"
  dataset          = %q
  recover_existing = true
`, name, ds)),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`recover_existing needs the BUCKET layout`),
			},
			{
				Config: bucketConfig(user, fmt.Sprintf(`
  name    = %q
  dataset = %q
  grants  = [{ principal_type = "EVERYONE", access = "READONLY", actions = ["GetObject"] }]
`, name, ds)),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)Invalid Attribute Combination.*actions`),
			},
		},
	})
}

// TestAccS3Bucket_licensed: versioning, audit and object lock, and the
// one-way guards around them. Needs a licensed TrueNAS; skipped on the lab
// boxes (none is licensed), which leaves these paths unit-tested only.
func TestAccS3Bucket_licensed(t *testing.T) {
	s3LicensedCheck(t)
	user := acctest.RandName("tfaccs3u")
	name := acctest.RandName("tfaccs3l")
	ds := acctest.TestPool() + "/" + name
	cleanupBucketDataset(t, ds)
	lockName := acctest.RandName("tfaccs3k")
	lockDS := acctest.TestPool() + "/" + lockName
	cleanupBucketDataset(t, lockDS)
	versioned := func(versioning, audit, extra string) string {
		return bucketConfig(user, fmt.Sprintf(`
  name           = %q
  dataset        = %q
  versioning     = %q
  audit          = %s
  audit_overflow = "DROP"
%s`, name, ds, versioning, audit, extra))
	}
	locked := func(objectLock bool) string {
		return acctest.ProviderConfig() + ownerFixture(user) + fmt.Sprintf(`
resource "truenas_s3_bucket" "k" {
  name                     = %q
  dataset                  = %q
  owner                    = truenas_user.u.username
  versioning               = "ENABLED"
  object_lock              = %t
  object_lock_default_mode = "GOVERNANCE"
  object_lock_default_days = 30
}
`, lockName, lockDS, objectLock)
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: versioned("ENABLED", `["PutObject", "DeleteObject"]`, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "versioning", "ENABLED"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "audit.#", "2"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "audit_overflow", "DROP"),
				),
			},
			{Config: versioned("ENABLED", `["PutObject", "DeleteObject"]`, ""), ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
			{
				Config:      versioned("OFF", `["PutObject", "DeleteObject"]`, ""),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Versioning cannot return to OFF`),
			},
			{
				Config: versioned("SUSPENDED", `["ALL"]`, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "versioning", "SUSPENDED"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "audit.#", "1"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "audit.0", "ALL"),
				),
			},
			{
				Config: versioned("OFF", `["ALL"]`, "  force_disable_versioning = true\n"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("truenas_s3_bucket.b", plancheck.ResourceActionUpdate),
				}},
				Check: resource.TestCheckResourceAttr("truenas_s3_bucket.b", "versioning", "OFF"),
			},
			{
				Config: locked(true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("truenas_s3_bucket.k", "object_lock", "true"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.k", "object_lock_default_mode", "GOVERNANCE"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.k", "object_lock_default_days", "30"),
				),
			},
			{
				Config:      locked(false),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Object lock cannot be disabled`),
			},
		},
	})
}

// TestAccS3Bucket_grantActions: a grant that lists S3 actions instead of an
// access level (TrueNAS 28.0 and later; 27.0 rejects the list at the schema).
func TestAccS3Bucket_grantActions(t *testing.T) {
	s3Check(t)
	if !acctest.ServerVersionAtLeast(t, 28, 0) {
		t.Skip("grant action lists need TrueNAS 28.0 or later (27.0 accepts access levels only)")
	}
	user := acctest.RandName("tfaccs3u")
	name := acctest.RandName("tfaccs3a")
	ds := acctest.TestPool() + "/" + name
	cleanupBucketDataset(t, ds)
	config := func(actions string) string {
		return bucketConfig(user, fmt.Sprintf(`
  name    = %q
  dataset = %q

  grants = [
    { principal_type = "EVERYONE", actions = [%s] },
    { principal_type = "USER", xid = truenas_user.u.uid, access = "READWRITE" },
  ]
`, name, ds, actions))
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config(`"GetObject", "ListBucket"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "grants.#", "2"),
					resource.TestCheckNoResourceAttr("truenas_s3_bucket.b", "grants.0.access"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "grants.0.actions.#", "2"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "grants.0.actions.0", "GetObject"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "grants.1.access", "READWRITE"),
					resource.TestCheckNoResourceAttr("truenas_s3_bucket.b", "grants.1.actions"),
				),
			},
			{Config: config(`"GetObject", "ListBucket"`), ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
			{
				Config: config(`"GetObject"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("truenas_s3_bucket.b", plancheck.ResourceActionUpdate),
				}},
				Check: resource.TestCheckResourceAttr("truenas_s3_bucket.b", "grants.0.actions.#", "1"),
			},
			{
				Config:                  config(`"GetObject"`),
				ResourceName:            "truenas_s3_bucket.b",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"force_disable_versioning", "recover_existing"},
			},
		},
	})
}
