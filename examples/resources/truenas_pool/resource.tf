# Create a pool from scratch.
#
# Identify disks by their STABLE SERIAL, not the kernel device name (sdX).
# Kernel names are reassigned across reboots and controller changes; the
# provider resolves any accepted form (serial, TrueNAS identifier,
# /dev/disk/by-id path, or sdX) to the same physical disk at plan time, so a
# config that pins disks by serial never plans a pool replacement when the
# device names shuffle. Discover serials with
# `midclt call disk.query '[]' '{"select": ["name", "serial"]}'` on the box.
#
# `topology` is a nested attribute, so it takes the `= { ... }` assignment
# form (not a bare `topology { ... }` block). Use "MIRROR"/"RAIDZ2"/etc.;
# for a single-disk vdev use "STRIPE".
#
# name and topology are effectively immutable: the provider refuses a
# post-create change to them (it will not destroy and recreate a pool). Adding
# prevent_destroy is recommended as defense-in-depth so a `terraform destroy`
# or `-replace` cannot erase the pool's data by accident either.
resource "truenas_pool" "tank" {
  name     = "tank"
  autotrim = false
  topology = {
    data = [
      { type = "MIRROR", disks = ["WD-WCC7K5PACL0V", "WD-WCC7K6ABXYZ1"] },
      { type = "MIRROR", disks = ["WD-WCC7K7CDEFG2", "WD-WCC7K8HIJKL3"] },
    ]
  }

  lifecycle {
    prevent_destroy = true
  }
}

# An encrypted pool (#80). Encryption is set when the pool is created and
# cannot be changed afterwards; the provider refuses such a change at plan
# time rather than recreate the pool. Every dataset on it is encrypted unless
# created otherwise.
#
# encryption_generate_key = true is what the TrueNAS UI does: TrueNAS makes the
# key and keeps it in its own configuration database, so the pool unlocks at
# boot. That is the only copy. Export the key (Storage > the pool > Export
# Key) and store it somewhere safe; without it the pool cannot be imported
# into another system or after a reinstall.
#
# Instead, encryption_key takes your own 64-character hex key, or
# encryption_passphrase a passphrase that TrueNAS does not store; a
# passphrase pool stays locked after every reboot until someone unlocks it.
# Both are write-only and never written to state.
resource "truenas_pool" "vault" {
  name                    = "vault"
  encryption              = true
  encryption_generate_key = true
  topology = {
    data = [
      { type = "MIRROR", disks = ["WD-WCC7K9MNOPQ4", "WD-WCC7KARSTUV5"] },
    ]
  }

  # Read back after apply:
  #   encryption_algorithm = "AES-256-GCM"
  #   key_format           = "HEX"
  #   locked               = false

  lifecycle {
    prevent_destroy = true
  }
}

# Datasets managed alongside the pool should build their name from the pool
# resource, so Terraform creates the pool before its datasets rather than
# racing them. See the truenas_dataset example for the full pattern.
resource "truenas_dataset" "data" {
  name = "${truenas_pool.tank.name}/data"
}
