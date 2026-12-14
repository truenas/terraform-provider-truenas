# A bucket on its own dataset (TrueNAS 27.0 and later). TrueNAS creates the
# dataset, which must not exist yet, and keeps objects under its s3data
# directory. Destroying the resource deregisters the bucket; the dataset and
# its objects stay.
resource "truenas_s3_bucket" "media" {
  name    = "media"
  dataset = "tank/s3/media"
  owner   = "svc_media" # any local account but root

  grants = [
    { principal_type = "EVERYONE", access = "READONLY" },
    { principal_type = "USER", xid = 3001, access = "READWRITE" },
  ]
}

# Omit dataset to have it created under the S3 service's
# managed_root_dataset (truenas_s3_config), named after the bucket.
resource "truenas_s3_bucket" "state" {
  name  = "tofu-state"
  owner = "svc_terraform"
}

# Serve an existing dataset's contents (an SMB or NFS share, say) read-only
# as S3 objects. DATASET-layout buckets are MULTIPROTOCOL: filesystem ACLs
# are enforced as well.
resource "truenas_s3_bucket" "docs" {
  name    = "docs"
  layout  = "DATASET"
  dataset = "tank/shares/docs"
  owner   = "svc_media"
}

# Register a dataset that already holds a bucket (one a destroyed
# truenas_s3_bucket left behind) instead of creating a new dataset.
resource "truenas_s3_bucket" "recovered" {
  name             = "media"
  dataset          = "tank/s3/media"
  owner            = "svc_media"
  recover_existing = true
}

# Licensed features: versioning (one-way: a plan back to OFF is refused
# unless force_disable_versioning = true, which destroys every stored
# version), object lock, snapshot versions and per-bucket audit.
resource "truenas_s3_bucket" "archive" {
  name    = "archive"
  dataset = "tank/s3/archive"
  owner   = "svc_media"

  versioning               = "ENABLED"
  object_lock              = true
  object_lock_default_mode = "GOVERNANCE"
  object_lock_default_days = 30
  snapshot_versions        = ["auto-*"]
  audit                    = ["PutObject", "DeleteObject"]
}
