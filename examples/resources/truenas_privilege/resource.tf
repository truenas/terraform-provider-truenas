resource "truenas_privilege" "backup_operators" {
  name         = "Backup Operators"
  local_groups = [1000] # GIDs of local groups
  # TrueNAS 27.0+ accepts only the predefined group roles:
  # FULL_ADMIN, READONLY_ADMIN, SHARING_ADMIN, REPLICATION_ADMIN.
  roles     = ["READONLY_ADMIN", "REPLICATION_ADMIN"]
  web_shell = false
}
