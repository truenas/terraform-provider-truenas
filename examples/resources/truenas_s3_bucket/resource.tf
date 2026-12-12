# An S3 bucket in its own ZFS dataset. With layout = "BUCKET" (the default)
# TrueNAS creates the dataset if it does not exist; with layout = "DATASET"
# an existing dataset is exposed read-only through S3. Omit `dataset` to let
# TrueNAS pick one under truenas_s3_config.managed_root_dataset.
resource "truenas_s3_bucket" "state" {
  name    = "tofu-state"
  dataset = "tank/s3/tofu-state"
  owner   = "svc_terraform"

  grants = [
    { principal_type = "EVERYONE", access = "READONLY" },
  ]

  # Licensed features: versioning/object lock/audit need TrueNAS Connect Plus
  # or an Enterprise licence. Versioning and object lock are one-way.
  versioning = "OFF"
}

# Destroying truenas_s3_bucket deregisters the bucket but keeps its dataset
# and every object in it. Delete the dataset separately when it is no longer
# needed.
