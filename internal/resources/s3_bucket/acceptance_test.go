// Copyright TrueNAS 2026
// SPDX-License-Identifier: MPL-2.0

package s3_bucket_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/truenas/terraform-provider-truenas/internal/acctest"
	"github.com/truenas/terraform-provider-truenas/internal/client"
	"github.com/truenas/terraform-provider-truenas/internal/resources/s3_config"
)

func bucketCheck(t *testing.T) {
	t.Helper()
	acctest.PreCheck(t)
	if _, err := acctest.Client().CallRead(context.Background(), "sharing.s3.query"); err != nil {
		if s3_config.IsUnavailable(err) {
			t.Skip("sharing.s3 does not exist on this box: S3 buckets require TrueNAS 27.0 or later")
		}
		t.Fatalf("sharing.s3.query: %v", err)
	}
}

type bucketCfg struct {
	name, dataset, user, group string
	enabled                    bool
	grants                     string
	permissions, ownership     string
	etag                       string
	max                        int
}

func (c bucketCfg) hcl() string {
	return acctest.ProviderConfig() + fmt.Sprintf(`
resource "truenas_group" "g" {
  name = %[3]q
}
resource "truenas_user" "u" {
  username     = %[2]q
  full_name    = "S3 bucket test"
  group_create = true
  groups       = [truenas_group.g.id]
  password     = "Tf-Acc-S3-Passw0rd!"
  smb          = false
  shell        = "/usr/sbin/nologin"
  home         = "/var/empty"
}
resource "truenas_s3_bucket" "b" {
  name                     = %[1]q
  dataset                  = %[4]q
  layout                   = "BUCKET"
  enabled                  = %[5]t
  owner                    = truenas_user.u.username
  grants                   = [%[6]s]
  permissions_model        = %[7]q
  object_ownership         = %[8]q
  versioning               = "OFF"
  snapshot_versions        = []
  snapshot_versions_max    = %[9]d
  multipart_etag           = %[10]q
  object_lock              = false
  object_lock_default_mode = null
  object_lock_default_days = null
  audit                    = null
  audit_overflow           = null
}
data "truenas_s3_bucket" "b" {
  name = truenas_s3_bucket.b.name
}
`, c.name, c.user, c.group, c.dataset, c.enabled, c.grants, c.permissions, c.ownership, c.max, c.etag)
}

// deleteBucketDataset deregisters any leftover test bucket and removes the
// dataset the bucket created, after Terraform's own destroy (which
// intentionally leaves the data in place).
func deleteBucketDataset(t *testing.T, dataset string, names ...string) {
	t.Helper()
	t.Cleanup(func() {
		ctx := context.Background()
		c := acctest.Client()
		for _, name := range names {
			raw, err := c.CallRead(ctx, "sharing.s3.query", [][]any{{"name", "=", name}})
			if err != nil {
				continue
			}
			var rows []struct {
				ID int64 `json:"id"`
			}
			if json.Unmarshal(raw, &rows) == nil {
				for _, row := range rows {
					_, _ = c.Call(ctx, "sharing.s3.delete", row.ID)
				}
			}
		}
		if _, err := c.CallJob(ctx, "pool.dataset.delete", dataset, map[string]any{"recursive": true}); err != nil && !client.IsNotFound(err) {
			t.Logf("cleanup: delete bucket dataset %s: %v", dataset, err)
		}
	})
}

func bucketGone(names ...string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		for _, name := range names {
			raw, err := acctest.Client().CallRead(context.Background(), "sharing.s3.query", [][]any{{"name", "=", name}})
			if err != nil {
				return err
			}
			var rows []map[string]any
			if err := json.Unmarshal(raw, &rows); err != nil {
				return err
			}
			if len(rows) != 0 {
				return fmt.Errorf("bucket %q still exists after destroy", name)
			}
		}
		return nil
	}
}

// TestAccS3Bucket_basic creates a BUCKET-layout bucket on its own dataset,
// updates name/enabled/grants/permissions/ownership/ETag/limit in place,
// switches the permissions model back to S3, imports, and destroys. The
// licensed features (versioning beyond OFF, object lock, audit values) are
// not set: the lab box is unlicensed.
func TestAccS3Bucket_basic(t *testing.T) {
	bucketCheck(t)
	pool := acctest.TestPool()
	name := acctest.RandName("tfaccs3b")
	dataset := fmt.Sprintf("%s/%s", pool, name)
	user := acctest.RandName("tfaccs3u")
	group := acctest.RandName("tfaccs3g")
	deleteBucketDataset(t, dataset, name, name+"-2")

	create := bucketCfg{
		name: name, dataset: dataset, user: user, group: group, enabled: true,
		grants:      `{ principal_type = "EVERYONE", access = "READONLY" }`,
		permissions: "S3", ownership: "BUCKET_OWNER_ENFORCED", etag: "MINTED", max: 64,
	}
	updated := create
	updated.name = name + "-2"
	updated.enabled = false
	updated.grants = `
    { principal_type = "EVERYONE", access = "READWRITE" },
    { principal_type = "USER", xid = truenas_user.u.uid, access = "READONLY" },
    { principal_type = "GROUP", xid = truenas_group.g.gid, access = "READWRITE" },
  `
	updated.permissions, updated.ownership = "MULTIPROTOCOL", "OBJECT_WRITER"
	updated.etag, updated.max = "COMPOSITE", 128
	reverted := updated
	reverted.permissions, reverted.ownership = "S3", "BUCKET_OWNER_ENFORCED"

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		CheckDestroy:             bucketGone(name, name+"-2"),
		Steps: []resource.TestStep{
			{
				Config: create.hcl(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("truenas_s3_bucket.b", "id"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "name", create.name),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "dataset", dataset),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "layout", "BUCKET"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "enabled", "true"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "owner", user),
					resource.TestCheckResourceAttrSet("truenas_s3_bucket.b", "owner_uid"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "locked", "false"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "grants.#", "1"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "versioning", "OFF"),
					resource.TestCheckNoResourceAttr("truenas_s3_bucket.b", "audit.#"),
					resource.TestCheckResourceAttr("data.truenas_s3_bucket.b", "dataset", dataset),
					resource.TestCheckResourceAttr("data.truenas_s3_bucket.b", "owner", user),
				),
			},
			{
				Config: updated.hcl(),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("truenas_s3_bucket.b", plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "name", updated.name),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "enabled", "false"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "grants.#", "3"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "permissions_model", "MULTIPROTOCOL"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "object_ownership", "OBJECT_WRITER"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "multipart_etag", "COMPOSITE"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "snapshot_versions_max", "128"),
				),
			},
			{
				// MULTIPROTOCOL -> S3 must send object_ownership in the same call.
				Config: reverted.hcl(),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("truenas_s3_bucket.b", plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "permissions_model", "S3"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "object_ownership", "BUCKET_OWNER_ENFORCED"),
				),
			},
			{
				Config:           reverted.hcl(),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
			},
			{
				ResourceName:      "truenas_s3_bucket.b",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}
