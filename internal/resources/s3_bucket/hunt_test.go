// Copyright TrueNAS 2026
// SPDX-License-Identifier: MPL-2.0

package s3_bucket_test

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/truenas/terraform-provider-truenas/internal/acctest"
)

// Value round-trips for the licensed bucket features (S3_VERSIONING and
// S3_AUDIT): every audit action, the ALL sentinel, auditing nothing, the
// return to inheriting, both audit overflow modes, every versioning
// transition the API allows and the forced one it does not, snapshot
// versions, both object-lock retention modes, and the guards around them.
// They need a licensed box (the X10 pair at 192.168.1.100); s3LicensedCheck
// skips elsewhere.

// bucketAuditActions are the per-bucket audit actions the API names, the
// ALL sentinel excluded (the service-level CreateBucket and ListAllMyBuckets
// never match a bucket but are accepted in its list).
var bucketAuditActions = []string{"GetObject", "PutObject", "DeleteObject", "GetObjectTagging", "PutObjectTagging",
	"DeleteObjectTagging", "ListBucket", "GetBucketLocation", "ListBucketMultipartUploads", "ListMultipartUploadParts",
	"AbortMultipartUpload", "PutObjectRetention", "PutObjectLegalHold", "ListAllMyBuckets", "GetObjectAcl", "PutObjectAcl",
	"GetBucketAcl", "PutBucketAcl", "PutBucketVersioning", "CreateBucket", "DeleteBucket"}

// bucketPolicyAuditActions exist from TrueNAS 28.0.
var bucketPolicyAuditActions = []string{"GetBucketPolicy", "PutBucketPolicy", "DeleteBucketPolicy"}

func hclList(items []string) string {
	q := make([]string, len(items))
	for i, s := range items {
		q[i] = strconv.Quote(s)
	}
	return "[" + strings.Join(q, ", ") + "]"
}

func emptyPlan(cfg string) resource.TestStep {
	return resource.TestStep{Config: cfg, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}}
}

// TestHuntS3Bucket_auditValues: every audit action, ALL, nothing, inherit;
// both overflow modes; import with audit set.
func TestHuntS3Bucket_auditValues(t *testing.T) {
	s3LicensedCheck(t)
	user := acctest.RandName("tfhunts3u")
	name := acctest.RandName("tfhunts3a")
	ds := acctest.TestPool() + "/" + name
	cleanupBucketDataset(t, ds)
	cfg := func(body string) string {
		return bucketConfig(user, fmt.Sprintf("  name    = %q\n  dataset = %q\n%s", name, ds, body))
	}
	actions := bucketAuditActions
	if acctest.ServerVersionAtLeast(t, 28, 0) {
		actions = append(append([]string{}, actions...), bucketPolicyAuditActions...)
	}
	all := cfg(fmt.Sprintf("  audit          = %s\n  audit_overflow = \"DROP\"\n", hclList(actions)))
	sentinel := cfg("  audit          = [\"ALL\"]\n  audit_overflow = \"BACKPRESSURE\"\n")
	nothing := cfg("  audit = []\n")
	inherit := cfg("")
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: all, Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("truenas_s3_bucket.b", "audit.#", strconv.Itoa(len(actions))),
				resource.TestCheckResourceAttr("truenas_s3_bucket.b", "audit.0", actions[0]),
				resource.TestCheckResourceAttr("truenas_s3_bucket.b", "audit_overflow", "DROP"))},
			emptyPlan(all),
			{Config: sentinel, Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("truenas_s3_bucket.b", "audit.#", "1"),
				resource.TestCheckResourceAttr("truenas_s3_bucket.b", "audit.0", "ALL"),
				resource.TestCheckResourceAttr("truenas_s3_bucket.b", "audit_overflow", "BACKPRESSURE"))},
			emptyPlan(sentinel),
			{
				Config:                  sentinel,
				ResourceName:            "truenas_s3_bucket.b",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"force_disable_versioning", "recover_existing"},
			},
			// An empty list audits nothing, which is not the same as inheriting.
			{Config: nothing, Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("truenas_s3_bucket.b", "audit.#", "0"),
				resource.TestCheckNoResourceAttr("truenas_s3_bucket.b", "audit_overflow"))},
			emptyPlan(nothing),
			// Removing both returns the bucket to the service defaults (null).
			{Config: inherit, Check: resource.ComposeTestCheckFunc(
				resource.TestCheckNoResourceAttr("truenas_s3_bucket.b", "audit"),
				resource.TestCheckNoResourceAttr("truenas_s3_bucket.b", "audit_overflow"))},
			emptyPlan(inherit),
		},
	})
}

// TestHuntS3Bucket_versioning: OFF -> ENABLED -> SUSPENDED -> ENABLED,
// snapshot versions while versioned, the refused way back to OFF, the forced
// one (which also clears the snapshot selection), and ENABLED again
// afterwards (new history). Import and data source with versioning on.
func TestHuntS3Bucket_versioning(t *testing.T) {
	s3LicensedCheck(t)
	user := acctest.RandName("tfhunts3u")
	name := acctest.RandName("tfhunts3v")
	ds := acctest.TestPool() + "/" + name
	cleanupBucketDataset(t, ds)
	cfg := func(body string) string {
		return bucketConfig(user, fmt.Sprintf("  name    = %q\n  dataset = %q\n%s", name, ds, body))
	}
	off := cfg("")
	enabled := cfg("  versioning = \"ENABLED\"\n")
	suspended := cfg("  versioning            = \"SUSPENDED\"\n  snapshot_versions     = [\"auto-*\", \"manual-?\"]\n  snapshot_versions_max = 8\n")
	enabledAgain := cfg("  versioning        = \"ENABLED\"\n  snapshot_versions = [\"auto-*\"]\n")
	forcedOff := cfg("  versioning               = \"OFF\"\n  force_disable_versioning = true\n")
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: off, Check: resource.TestCheckResourceAttr("truenas_s3_bucket.b", "versioning", "OFF")},
			{Config: enabled, Check: resource.TestCheckResourceAttr("truenas_s3_bucket.b", "versioning", "ENABLED")},
			emptyPlan(enabled),
			{Config: suspended, Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("truenas_s3_bucket.b", "versioning", "SUSPENDED"),
				resource.TestCheckResourceAttr("truenas_s3_bucket.b", "snapshot_versions.#", "2"),
				resource.TestCheckResourceAttr("truenas_s3_bucket.b", "snapshot_versions_max", "8"))},
			emptyPlan(suspended),
			{
				Config:                  suspended,
				ResourceName:            "truenas_s3_bucket.b",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"force_disable_versioning", "recover_existing"},
			},
			{Config: enabledAgain, Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("truenas_s3_bucket.b", "versioning", "ENABLED"),
				resource.TestCheckResourceAttr("truenas_s3_bucket.b", "snapshot_versions.#", "1"),
				resource.TestCheckResourceAttr("truenas_s3_bucket.b", "snapshot_versions_max", "64"))},
			{Config: enabledAgain + "\ndata \"truenas_s3_bucket\" \"b\" {\n  name       = truenas_s3_bucket.b.name\n  depends_on = [truenas_s3_bucket.b]\n}\n",
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.truenas_s3_bucket.b", "versioning", "ENABLED"),
					resource.TestCheckResourceAttr("data.truenas_s3_bucket.b", "snapshot_versions.#", "1"))},
			// Plain OFF is refused at plan time.
			{Config: off, PlanOnly: true, ExpectError: regexp.MustCompile(`Versioning cannot return to OFF`)},
			// Forced OFF goes through sharing.s3.force_disable_versioning and
			// clears the snapshot selection.
			{Config: forcedOff,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("truenas_s3_bucket.b", plancheck.ResourceActionUpdate)}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "versioning", "OFF"),
					resource.TestCheckResourceAttr("truenas_s3_bucket.b", "snapshot_versions.#", "0"))},
			emptyPlan(forcedOff),
			// Versioning can start over afterwards.
			{Config: enabled, Check: resource.TestCheckResourceAttr("truenas_s3_bucket.b", "versioning", "ENABLED")},
			emptyPlan(enabled),
		},
	})
}

// TestHuntS3Bucket_objectLock: lock with GOVERNANCE, switch to COMPLIANCE
// with the longest period, drop the default rule, and the three refusals:
// unlocking, forcing versioning off while locked, and locking a
// MULTIPROTOCOL bucket.
func TestHuntS3Bucket_objectLock(t *testing.T) {
	s3LicensedCheck(t)
	user := acctest.RandName("tfhunts3u")
	name := acctest.RandName("tfhunts3k")
	ds := acctest.TestPool() + "/" + name
	cleanupBucketDataset(t, ds)
	cfg := func(body string) string {
		return bucketConfig(user, fmt.Sprintf("  name    = %q\n  dataset = %q\n%s", name, ds, body))
	}
	governance := cfg("  versioning               = \"ENABLED\"\n  object_lock              = true\n  object_lock_default_mode = \"GOVERNANCE\"\n  object_lock_default_days = 1\n")
	compliance := cfg("  versioning               = \"ENABLED\"\n  object_lock              = true\n  object_lock_default_mode = \"COMPLIANCE\"\n  object_lock_default_days = 36500\n")
	noRule := cfg("  versioning  = \"ENABLED\"\n  object_lock = true\n")
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: governance, Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("truenas_s3_bucket.b", "object_lock", "true"),
				resource.TestCheckResourceAttr("truenas_s3_bucket.b", "object_lock_default_mode", "GOVERNANCE"),
				resource.TestCheckResourceAttr("truenas_s3_bucket.b", "object_lock_default_days", "1"))},
			emptyPlan(governance),
			{Config: compliance, Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("truenas_s3_bucket.b", "object_lock_default_mode", "COMPLIANCE"),
				resource.TestCheckResourceAttr("truenas_s3_bucket.b", "object_lock_default_days", "36500"))},
			emptyPlan(compliance),
			{
				Config:                  compliance,
				ResourceName:            "truenas_s3_bucket.b",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"force_disable_versioning", "recover_existing"},
			},
			{Config: noRule, Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("truenas_s3_bucket.b", "object_lock", "true"),
				resource.TestCheckNoResourceAttr("truenas_s3_bucket.b", "object_lock_default_mode"),
				resource.TestCheckNoResourceAttr("truenas_s3_bucket.b", "object_lock_default_days"))},
			emptyPlan(noRule),
			// Unlocking is refused at plan time.
			{Config: cfg("  versioning = \"ENABLED\"\n"), PlanOnly: true, ExpectError: regexp.MustCompile(`Object lock cannot be disabled`)},
			// Forcing versioning off is let through by the provider and
			// refused by TrueNAS: a locked bucket keeps its history.
			{Config: cfg("  object_lock              = true\n  versioning               = \"OFF\"\n  force_disable_versioning = true\n"),
				ExpectError: regexp.MustCompile(`(?s)object lock`)},
			// MULTIPROTOCOL and object lock exclude each other on the server.
			{Config: cfg("  versioning        = \"ENABLED\"\n  object_lock       = true\n  permissions_model = \"MULTIPROTOCOL\"\n"),
				ExpectError: regexp.MustCompile(`(?s)MULTIPROTOCOL|object lock|Object lock`)},
		},
	})
}
