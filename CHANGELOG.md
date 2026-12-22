# Changelog

All notable changes to this provider are documented in this file. The format
is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and
this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [1.12.0] - 2026-12-22

### Added
- **`truenas_pool`: create encrypted pools**
  ([#80](https://github.com/truenas/terraform-provider-truenas/issues/80)).
  New attributes `encryption`, `encryption_generate_key`, `encryption_key`,
  `encryption_passphrase`, `encryption_algorithm` and
  `encryption_pbkdf2iters` pass TrueNAS's pool encryption options to
  `pool.create`, the same choice the TrueNAS UI offers when it creates a pool.
  `encryption_key` and `encryption_passphrase` are write-only and never stored
  in state. The pool's root dataset is read back into `encryption`,
  `encryption_algorithm`, `encryption_pbkdf2iters`, `key_format` and
  `locked`, which the `truenas_pool` data source now reports too. Encryption
  is fixed when a pool is created: a later change is refused at plan time
  rather than destroying and recreating the pool. As with `truenas_dataset`,
  TrueNAS 26.0 and later always use AES-256-GCM and another algorithm is
  refused at plan time; 27.0 and later also need at least 1,300,000 PBKDF2
  iterations for a passphrase (25.10: 100,000).

### Fixed
- **GitHub release notes are filled in by the release job.** v1.11.1 was
  published with an empty release body: `.goreleaser.yml` had
  `changelog: disable: true`, and GoReleaser only reads the `--release-notes`
  file inside the changelog step it was told to skip. The setting is gone, and
  a new release step (`scripts/check-release-notes.sh`) fails the job when the
  published body does not match the version's CHANGELOG.md section. The
  v1.11.1 notes were added by hand.

## [1.11.1] - 2026-12-20

### Fixed
- **`truenas_app`: an app that crashes briefly while starting no longer fails
  the apply with "inconsistent result"**
  ([#79](https://github.com/truenas/terraform-provider-truenas/issues/79)).
  When a container exits during startup, its restart policy brings it back
  and TrueNAS reports the app `CRASHED` in between. Create and update read the
  app back as soon as it left `DEPLOYING` (#28), so a crash in that window
  came back as `running = false` and `state = CRASHED` and failed the apply,
  although the change had gone through. TrueNAS also reports `RUNNING` for a
  moment on each restart, and on 25.10 shows `STOPPED` instead of `CRASHED`
  between restarts. With `running = true` the provider now waits, up to the
  same 10 minutes, until the app has been `RUNNING` for 15 seconds without
  interruption. An app that still is not running then fails with an error
  that names it and its state, and its state is saved, so the next apply
  starts it again.

### Changed
- GitHub releases now carry release notes: the release workflow takes the
  version's section of this file (`scripts/release-notes.sh`) and fails when
  it is missing or empty. Releases v1.6.1 through v1.11.0, which went out
  with empty notes, were backfilled from their sections.

## [1.11.0] - 2026-12-17

### Added
- `truenas_failover_become_passive` lifecycle action (Terraform 1.14 and
  later): a controlled failover of a TrueNAS Enterprise HA pair. It checks
  that failover is licensed, that the connected controller is MASTER and that
  failover is enabled with no disabled reasons, calls
  `failover.become_passive` (TrueNAS reboots the active controller to hand
  over), then waits for the other controller to become MASTER and settle and,
  with `wait_for_peer = true` (the default), for the rebooted controller to
  report BACKUP again. `timeout` bounds the wait (default 900 seconds).

### Changed
- The release workflow runs only in the public repository; a release tag
  pushed to the private mirror no longer starts a job that fails at the
  signing-key import.
- The release workflow imports the signing key with the repository's own
  `scripts/ci-import-gpg.sh` (import, preset the passphrase in gpg-agent,
  verify a test signature) instead of the third-party
  `crazy-max/ghaction-import-gpg` action, so the one CI job that handles the
  key runs only code from this repository.

### Fixed
- **`truenas_smb_config` and `truenas_smb_share` work on TrueNAS 28.0 builds
  that removed `aapl_extensions`, `multichannel` and the share option
  `streams`.** The 28.0 daily builds (MASTER 20261213) no longer accept
  `aapl_extensions` or `multichannel` on `smb.update` ("Extra inputs are not
  permitted") and no longer carry `streams` in any share purpose's options,
  which made every `truenas_smb_config` apply fail and every
  `truenas_smb_share` plan `options.streams = false` after apply. The provider now reads the server's own method schema
  (`core.get_methods`, cached per run) and leaves a removed field out of the
  payload; both read back unset there. Configuring a removed field is an
  apply-time error naming it. Older releases are unchanged.
- **`truenas_user` no longer drops server-added group memberships on
  update** ([#78](https://github.com/truenas/terraform-provider-truenas/issues/78)).
  TrueNAS adds `builtin_users` to an SMB user by itself; the provider keeps
  such memberships out of `groups` so they do not show as drift, but
  `user.update` replaces the whole list, so any change to `groups` sent only
  the configured ids and the user silently lost `builtin_users` (and with it
  SMB access granted through that group). The memberships filtered out on
  read, including after an import, are now remembered and merged back into
  every update. To remove one through Terraform, list its id in `groups`,
  apply, then take it out.
- **`truenas_smb_share`: a non-LEGACY share no longer reads its flat legacy
  attributes back as `false` / `0` / `""` / `[]`**
  ([#72](https://github.com/truenas/terraform-provider-truenas/issues/72)).
  `terraform plan -generate-config-out` wrote those values into the generated
  block for an imported `DEFAULT_SHARE`, and the provider's own validation then
  refused them as LEGACY_SHARE-only. `recyclebin`, `guestok`, `acl`,
  `durablehandle`, `streams`, `timemachine`, `timemachine_quota`, `home`,
  `vuid`, `hostsallow` and `hostsdeny` now read back unset for every purpose
  other than `LEGACY_SHARE`, so the generated configuration applies as is.
- `truenas_s3_bucket`: removing `audit` or `audit_overflow` from the
  configuration now sends null, so the bucket goes back to inheriting the
  service's `default_audit` / `default_audit_overflow`; before, nothing was
  sent and the old per-bucket setting stayed in force. Found by the new
  licensed-feature round-trip tests (`TestHuntS3Bucket_*`), run on an X10 HA
  pair licensed for S3_VERSIONING and S3_AUDIT: every audit action, `["ALL"]`,
  an empty list, every versioning transition including the forced return to
  `OFF`, snapshot versions, and both object-lock retention modes.

## [1.10.0] - 2026-12-14

### Added
- `truenas_s3_bucket` resource and data source (TrueNAS 27.0 and later; the
  `sharing.s3` API): S3 buckets on ZFS datasets. The default `BUCKET` layout
  has TrueNAS create the dataset (or, with no `dataset` set, one under the
  service's `managed_root_dataset`); the `DATASET` layout serves an existing
  dataset read-only. Covers owner, grants (access levels, or on 28.0 a list
  of S3 actions), permissions model, object ownership, multipart ETag mode,
  snapshot versions, and the licensed versioning, object lock and per-bucket
  audit settings. Destroying the resource deregisters the bucket and leaves
  the dataset and its objects in place; `recover_existing = true` registers
  such a dataset again (`sharing.s3.recover`). One-way settings are guarded
  at plan time: `object_lock` cannot go back to `false`, and `versioning`
  cannot return to `OFF` unless `force_disable_versioning = true` accepts the
  loss of every stored object version. See the "S3 state backend" and "Data
  Safety" guides.

### Changed
- `truenas_s3_config` and the "S3 state backend" guide no longer say buckets
  have no TrueNAS API; they point at `truenas_s3_bucket`.
- The "S3 state backend" guide and the `truenas_s3_access_key` example grant
  the predefined `SHARING_ADMIN` role instead of `SHARING_S3_WRITE`: TrueNAS
  27.0 and later refuse fine-grained roles in a privilege ("Using custom
  privilege sets is deprecated and will be removed in TrueNAS 28. Only the
  predefined group roles may be granted").

### Security
- Built with Go 1.26.12 and golang.org/x/net 0.64.0: closes the net/http
  advisories govulncheck reported against 1.26.11 (GO-2026-7049, GO-2026-7051
  and one more stdlib fix) and two in x/net 0.60.0.

### Fixed
- **`truenas_privilege` now works with the role restriction in TrueNAS 27.0
  and later.** TrueNAS 27.0 and 28.0 let a privilege grant only the four
  predefined group roles (`FULL_ADMIN`, `READONLY_ADMIN`, `SHARING_ADMIN`,
  `REPLICATION_ADMIN`) and reject the fine-grained roles (`SHARING_READ`,
  `SHARING_S3_WRITE`, …) that 25.10 still accepts. On a 27.0 or later server the provider now
  checks the configured roles against the server's `privilege.roles` catalog
  before calling the API and reports which roles are not accepted and which
  predefined roles are, instead of the API's generic `roles.0` error. The
  `roles` description, the example and the acceptance test no longer use
  fine-grained roles.

## [1.9.3] - 2026-11-16

### Fixed
- **Set-valued list attributes no longer show a spurious in-place change when
  TrueNAS returns the same elements in a different order.** A list whose order
  is not meaningful (a host allow-list, a set of networks, member ports,
  command lists, …) was compared position-by-position, so when the API
  reported the same entries in another order than the configuration listed
  them, every `plan` proposed an update that never converged. These attributes
  now compare as sets, so a reorder is a no-op while a real membership change
  still diffs — the same class of bug as the pool topology fix in 1.9.1
  ([#66](https://github.com/truenas/terraform-provider-truenas/issues/66)).
  Affected: `truenas_iscsi_initiator.initiators`; `truenas_smb_share`
  `hostsallow`/`hostsdeny` (including the nested `options` and audit
  `watch_list`/`ignore_list`); `truenas_nfs_share` `networks`/`hosts`;
  `truenas_nfs_config` `bindip`/`protocols`; `truenas_user` and `truenas_group`
  `sudo_commands`/`sudo_commands_nopasswd`; `truenas_replication_task`
  `source_datasets`/`exclude`/`properties_exclude`/`naming_schema`/
  `also_include_naming_schema`; `truenas_network_config.hosts`;
  `truenas_network_interface` `bridge_members`/`lag_ports`; and
  `truenas_iscsi_target.auth_networks`. Attributes whose order is significant
  (NFS security flavors, DNS search domains, SMB DFS target paths) are
  unchanged.

## [1.9.2] - 2026-11-16

### Fixed
- **`truenas_filesystem_acl` with `recursive = true` no longer re-owns the
  tree on an ACL-only change**
  ([#67](https://github.com/truenas/terraform-provider-truenas/issues/67),
  reported with the full analysis by @deepflame). With `uid`/`gid` omitted the
  plan carries the path's current owner from state, and the provider sent it
  back to `filesystem.setacl`, which with `options.recursive` chowns every file
  and directory under the path: every child ended up owned by the root's
  owner, contrary to "omit to leave the path's existing owner unchanged".
  `uid` and `gid` are now sent only when they change (on create when
  configured, on update when they differ from state), so the middleware
  leaves each file's owner alone. A configured owner change is still applied
  recursively, and only the half that changed. Reproduced and verified on
  TrueNAS 25.10, 26.0 and 28.0. **If you applied an ACL change with
  `recursive = true` on 1.9.1 or earlier, check the ownership of the files
  under that path.**
- `truenas_filesystem_permissions` had the same fault for all three
  attributes: with `recursive = true`, changing only `mode` re-owned every
  file to the root's owner, and changing only `uid`/`gid` gave every file the
  directory's mode (a `0640` file became `0755`). Only the attributes that
  change are sent now; an update that changes none makes no call. An
  owner-only change goes through `filesystem.chown`, because
  `filesystem.setperm` refuses a request without a mode: this also fixes a
  configuration that sets only `uid`/`gid` (no `mode`), which could not be
  created.

## [1.9.1] - 2026-11-14

### Security
- Built with Go 1.26.11, which fixes an HTTP/1 server crash caused by a
  `MaxBytesReader` header race in the standard library's `net/http`
  ([GO-2026-6859](https://pkg.go.dev/vuln/GO-2026-6859)).

### Fixed
- `truenas_pool`: a mirror, RAIDZ, log, cache, or spare whose member disks are
  listed in configuration in a different order than TrueNAS reports them — which
  happens whenever the disks are named by their stable serials (or any form
  other than the kernel `sdX` order `pool.query` returns) — no longer reads as a
  topology change. The plan compared members positionally, so a re-ordered list
  of the same physical disks looked like a different vdev and the apply was
  refused with "Pool topology cannot be changed in place". Members are now
  compared as a set, so only a genuine membership change forces replacement
  ([#66](https://github.com/truenas/terraform-provider-truenas/issues/66)).

## [1.9.0] - 2026-11-09

Fixes and additions from a user's OpenTofu usage log (TrueNAS 27, provider
1.8.0). The rule they asked for, now in the OpenTofu guide: everything a
configuration needs as part of a plan is a resource or attribute, available
in OpenTofu as well as Terraform; actions stay an extra for one-off
operations.

### Added
- `truenas_vm_power`: the power state of a VM as its own resource (`vm_id`,
  `running`, `overcommit`, `restart_triggers`), so it can be ordered after the
  VM's `truenas_vm_device` resources and a new VM boots with its disks and
  NICs attached (log #1; `running = true` on `truenas_vm` started the VM
  before its devices existed, and the VM cannot depend on its own devices).
  `restart_triggers` restarts a running VM when a referenced value changes
  (for example a disk device's `attributes`). Read back from `vm.status`, so a
  VM started or stopped outside Terraform plans its way back. Destroying the
  resource leaves the VM as it is. Leave `running` unset on the `truenas_vm`.
  Works in OpenTofu (the `truenas_vm_start` / `_stop` / `_restart` actions do
  not).
- `truenas_vm`: `restart_on_update` (log #6). When true, a settings change
  (memory, CPUs, cpu_mode, ...) on a running VM restarts it with `vm.restart`
  so the change takes effect now instead of at the guest's next start.
  Default false, the previous behaviour.
- `truenas_dataset` and `truenas_zvol`: `origin` clones the dataset or zvol from
  a snapshot (`pool.snapshot.clone`) instead of creating it empty, for golden
  images (log #7): `origin = truenas_snapshot.golden.id` ("pool/ds@snap"). The
  clone shares the snapshot's blocks until it diverges; the configured
  properties (compression, comments, a larger `volsize`, thick provisioning via
  `refreservation = volsize` when `sparse = false`) are applied after the clone.
  Create-only: a different origin is a different disk, so changing it replaces
  the resource (the destroy half needs `force_destroy = true`). A clone keeps
  its origin's `volblocksize` (another value is an error) and inherits its
  encryption (the encryption inputs cannot be combined with `origin`). ZFS
  cannot destroy a snapshot while clones exist: referencing the
  `truenas_snapshot` in `origin` makes Terraform destroy clones first. Read
  back from the ZFS `origin` property (null when not a clone), so an imported
  clone round-trips; also exposed on the data sources. Works on 25.10, 26.0
  and 28.0.
- `truenas_s3_config` and `truenas_s3_access_key` (TrueNAS 27.0 and later; the
  `s3.*` API; log #2): the S3 service configuration (listeners, servers,
  certificate, region, log level, default audit list, global grants,
  `managed_root_dataset`) and S3 access keys (generated, or supplied via the
  write-only `secret_wo`; rotation with `rotate_version`; expiry;
  `manage_buckets`), plus data sources for both. Buckets have no TrueNAS API:
  a key with `manage_buckets` creates them through the S3 protocol (the aws or
  minio provider). On older releases the resources fail with "S3 API not
  available on this TrueNAS release". A non-empty `default_audit` needs an
  Enterprise licence (TrueNAS refuses it otherwise).
- Guides: "OpenTofu" (what is shared, what is Terraform-only, and the
  resource or attribute for each Terraform-only operation; log #9) and "S3
  state backend" (a TrueNAS S3 service as the Terraform/OpenTofu
  `backend "s3"`, with the settings that work).

### Fixed
- `truenas_vm_device`: a SPICE `DISPLAY` device with `port` and `web_port`
  left out or null is created with ports from `vm.port_wizard`, as the UI
  does, instead of failing "Spice server port must not be same as web port"
  (log #4: the middleware validates the device before it fills the
  documented auto-assignment). On an update the null ports are not sent (the
  server keeps the assigned ones), and a null-valued key in `attributes` is
  never drift. A device delete refused because the VM is running now says to
  stop the VM first (Terraform destroys devices before the VM).
- `truenas_app` docs: `running` now says that a new app runs once at create
  whatever it is set to (`app.create` installs and starts; TrueNAS has no
  create-stopped option), so first-start initialisation happens before any
  data can be put in place (log #8).

## [1.8.0] - 2026-11-03

### Added
- `truenas_certificate`: write-only `certificate_wo` and `privatekey_wo` (#65)
  for `CERTIFICATE_CREATE_IMPORTED` (`privatekey_wo` also for
  `CERTIFICATE_CREATE_IMPORTED_CSR`), so both can come from an ephemeral
  resource and never reach state or saved plans. The public PEM is still read
  back into `certificate`; `privatekey` stays null. One trigger,
  `certificate_wo_version`, covers the pair; bumping it **replaces** the
  certificate (TrueNAS cannot change the key under an existing one), so use
  `lifecycle { create_before_destroy = true }` to have dependents re-pointed
  before the old certificate is destroyed, and change `name` with the version
  (TrueNAS requires unique certificate names). Requires Terraform 1.11.

## [1.7.0] - 2026-11-03

### Changed
- **`truenas_dataset` and `truenas_zvol` rename in place.** Changing `name`
  no longer plans a replacement (hunt finding F8: the destroy half took the
  data with it). It is applied with `pool.dataset.rename`: data, child
  datasets and snapshots move with the dataset and its ZFS guid is unchanged.
  The resource identity is now that guid (new Computed `guid` attribute,
  identity schema v1 with an upgrader from the v0 name identity; state from
  1.6.1 and earlier gets the guid on the first refresh without planning a
  change). `id` stays the name and import still takes the name; the guid and
  `import { identity = { guid = ... } }` are accepted too. A dataset renamed
  outside Terraform is found again by guid (the plan renames it back).
  **Read the warning before renaming anything in production:**
  - TrueNAS performs **no safety checks** on a rename (the API says so).
    SMB and NFS shares, iSCSI extents, NVMe-oF namespaces, periodic snapshot,
    replication, rsync and cloud sync tasks and VM disks that point at the old
    path or name are **not updated** by TrueNAS and are broken until
    re-pointed. A zvol under a live iSCSI extent or NVMe-oF namespace goes
    offline for its initiators.
  - The provider therefore queries those services first and **refuses the
    rename** while any of them references the dataset, zvol or a descendant,
    listing them. `allow_rename_in_use = true` (new attribute on both
    resources) skips the refusal.
  - Other Terraform resources that reference the dataset's `name` or
    `mountpoint` plan their own update or replacement in the same apply
    (`mountpoint` is planned as the new `/mnt/<name>`), so there is a window
    between the rename and their update with a broken path. A
    `truenas_snapshot` that references the dataset plans a replacement, which
    is a new snapshot, not the old point in time.
  - A rename cannot change the pool or move the dataset into itself; both
    fail at plan time.
  The 1.6.1 destroy guard is unchanged: destroying a non-empty dataset or a
  zvol that holds data still needs `force_destroy = true`.
- `truenas_dataset` / `truenas_zvol` data sources and list resources (`terraform
  query`) expose `guid`.
- **`truenas_pool` no longer destroys a pool that holds data.** `terraform
  destroy` (or removing the resource from the configuration) ran `pool.export`
  with `destroy = true` unconditionally, erasing every dataset, zvol, snapshot
  and file on the pool. It is now refused while the pool holds anything, and
  the error lists what it found; `force_destroy = true` on the pool restores
  the old behaviour deliberately. An empty, freshly created pool still
  destroys without the flag.
- **`truenas_snapshot` refuses a destroy-and-recreate at plan time.** A change
  to `dataset`, `name` or `recursive` replaces the snapshot, which destroys the
  point-in-time copy and takes a new one of the data as it is now. The plan now
  fails with an explanation unless `allow_recreate = true`. (TrueNAS can rename
  a snapshot in place on 25.10 and 28.0 but not on 26.0, so an automatic rename
  is not offered yet.)

### Added
- A **Data Safety** guide listing every way the provider can destroy data, the
  guard in front of each, and the opt-in that removes it; and a unit test that
  fails the build when a destructive API call appears outside a guarded,
  listed call site.

## [1.6.2] - 2026-10-31

### Fixed
- **1.6.1 could not be installed.** The Terraform Registry holds checksums
  from a first build of the 1.6.1 release that was deleted and rebuilt a few
  minutes later, so `terraform init` failed with "checksum list has unexpected
  SHA-256 hash" on every platform (#63). 1.6.2 is the same code, released
  once. Do not pin 1.6.1.

## [1.6.1] - 2026-10-30

### Fixed
- **Upgrading from 1.5.x no longer blocks Terraform.** 1.6.0 made these
  stored attributes write-only without migrating state, so any 1.5.x state
  containing them failed every `plan`, `apply` and `destroy` with
  "Invalid resource state upgrade ... returned a value for the write-only
  attribute": `truenas_filesystem_acl` and `truenas_filesystem_permissions`
  `recursive`/`traverse`, `truenas_rsync_task` `validate_rpath`/`ssh_keyscan`,
  `truenas_ntp_server` `force`, `truenas_tunable` `update_initramfs`,
  `truenas_ipmi_lan` `apply_remote`. Each resource now carries a schema
  version and a state upgrader that drops the stored value; the configuration
  still supplies it.
- `truenas_nfs_share` and `truenas_smb_share`: importing an existing share with
  a minimal configuration (or upgrading from 1.5.x) no longer rewrites it on
  the next apply. 1.6.0 gave `comment`, `enabled`, `ro`, `browsable`, `abe`,
  `audit` (SMB) and `comment`, `enabled`, `ro`, `networks`, `hosts`,
  `maproot_*`, `mapall_*`, `security`, `expose_snapshots` (NFS) schema
  defaults, so an adopted read-only, disabled, subnet-restricted export was
  planned (and applied) as writable, enabled and exported to everyone, and
  SMB shares created by 1.5.x were silently enabled on the first apply after
  upgrading. An attribute the configuration never set now keeps the server's
  value; one that was set and later removed from the configuration is still
  reset to the server default (the 1.6.0 behaviour for B-113/B-114), tracked
  per resource in private state. `purpose` and `audit` no longer show as
  "(known after apply)" on unrelated SMB share updates.
- The same import rewrite was fixed on `truenas_reporting_exporter`
  (`attributes.prefix`, `update_every`, `buffer_on_failures`,
  `send_names_instead_of_ids`, `matching_charts`),
  `truenas_keychain_ssh_connection` (`port`, `username`, `connect_timeout`),
  `truenas_webshare` (`enabled`, `is_home_base`), `truenas_cloud_backup`
  (`description`), `truenas_iscsi_auth` (`peeruser`: importing a mutual-CHAP
  entry with a minimal configuration used to turn mutual CHAP off on the
  first apply) and `truenas_replication_task` (`transport`). A replication
  task configured with `ssh_credentials` and no `transport` is no longer
  rejected at plan time: on create it is SSH, and an imported task keeps the
  transport it has. A provider-wide test now fails on any new schema default
  of this shape.
- `truenas_vm_device`: with `attributes_secrets_wo` in use, an `attributes`
  JSON string that was not byte-identical to the provider's own encoding (a
  heredoc, different key order or spacing) planned a "whitespace changes"
  update on every run. State now keeps the configured string unless a value
  actually changed on the server. After importing a device, an update driven
  by another attribute (such as setting `attributes_secrets_wo_version`) no
  longer makes the following plan strip server-added keys from `attributes`.
- `truenas_iscsi_auth`: on TrueNAS 25.10, updating the mutual-CHAP entry
  (`discovery_auth = "CHAP_MUTUAL"`), for example to rotate a secret, failed
  with "Cannot specify CHAP_MUTUAL as only one such entry is permitted"
  because the server counted the entry being updated (fixed in TrueNAS 26.0).
  The provider now applies such an update as CHAP and switches back to
  CHAP_MUTUAL in a second call on 25.10.
- `truenas_certificate`: an imported CSR with `digest_algorithm` in the
  configuration planned an update on every run (the API returns null for a
  CSR's digest). The digest is now read from the CSR's or certificate's
  signature algorithm.
- `truenas_user`: the smallest configuration (`username`, `full_name`,
  `password`) failed at apply with the API's "Enter either a group name or
  create a new group". A new user with neither `group` nor `group_create`
  now gets `group_create = true`, as in the UI; a new user with no `password`
  and no `password_disabled = true` is a plan-time error that names both
  options instead of the API's "Password is required" at apply.
- `truenas_dataset` and `truenas_zvol`: `compression = "GZIP-6"` created the
  dataset and then failed with "inconsistent result after apply" on TrueNAS
  28.0 (ZFS stores its default gzip level as plain `gzip`) and was rejected
  outright by 25.10/26.0. It is now sent and compared as `GZIP`, so the
  configured spelling round-trips on every release.
- `truenas_dataset` and `truenas_zvol`: destroying a dataset that still holds
  files, or a zvol that holds data, is now refused unless
  `force_destroy = true` — like a dataset with children or snapshots already
  was. This also covers the destroy half of a replacement: changing `name`
  (which recreates the dataset, since Terraform does not allow the resource
  identity to change in place) used to silently take the contents with it.
  To rename a dataset keep the data: rename it on TrueNAS, then
  `terraform state rm` + `terraform import` under the new name. A dataset
  used as a `truenas_user` home counts as non-empty (TrueNAS seeds it with
  shell profile files), so give it `force_destroy = true` if it is meant to
  go with the user.

## [1.6.0] - 2026-10-29

### Changed
- **Breaking:** write-only secrets (`*_wo` with a `*_wo_version`) are now sent
  on create and on an update only when their `*_wo_version` changes, instead
  of on every update. A secret changed in config without bumping its version
  is no longer applied. Exceptions where TrueNAS requires the secret anyway:
  `truenas_user` when `smb` is turned on, `truenas_iscsi_auth` when mutual
  CHAP is turned on, `truenas_nvmet_host` when a key is added or removed, and
  `truenas_cloudsync_task`/`truenas_replication_task` when encryption is
  turned on. For `truenas_user` this means an unrelated update no longer
  re-hashes the password or resets `last_password_change`, so
  `max_password_age` now works. Applies to 18 resources, including
  `truenas_user`, `truenas_iscsi_auth`, `truenas_nvmet_host`,
  `truenas_cloud_backup`, `truenas_app_registry`, `truenas_truecommand_config`,
  `truenas_ups_config`, `truenas_kerberos_keytab` and `truenas_vm_device`.
- **Breaking:** `truenas_vm_device.attributes` is no longer sensitive, so plans
  and generated configuration show device settings. A `password` inside
  `attributes` is now a plan-time error: set it with `attributes_secrets_wo`
  (and `attributes_secrets_wo_version`). The password is never stored in
  state.
- **Breaking:** `truenas_dataset` and `truenas_zvol` no longer delete
  recursively. Destroying (or replacing) a dataset or zvol that has child
  datasets, zvols or snapshots now fails with an error naming them, instead of
  silently deleting everything under it — including children Terraform does
  not manage. Destroy the children first (reference them from Terraform so the
  order is automatic), delete them yourself, or set the new `force_destroy =
  true` to delete recursively. Snapshots are never deleted without
  `force_destroy`. A replacement uses the `force_destroy` value already in
  state, so set it in an apply before the change that forces replacement.
- **Breaking:** `truenas_system_advanced.syslogservers` (resource and data
  source) is now a list of objects `{host, transport, tls_certificate}`,
  matching the TrueNAS API. Remote syslog servers can now be configured (at
  most 2; `tls_certificate` requires `transport = "TLS"`), and a box with a
  remote syslog server no longer fails refresh, import and data-source reads.
- **Breaking:** `truenas_nvmet_subsys.ieee_oui` must be hex with a `0x` prefix
  (e.g. `0x005056`). An all-digit value broke create and left an orphan
  subsystem, and other forms reached the kernel as the wrong OUI or were
  silently ignored.
- `truenas_iscsi_initiator`: leaving `initiators` (or `comment`) out of config
  now keeps the server value. Before, any update sent an empty list, which
  silently opened the initiator group to every initiator. Set `initiators = []`
  explicitly to allow all.
- `truenas_smb_share`: changing `purpose` without configuring `options` resets
  `options` to the new purpose's server defaults. Setting a flat legacy
  attribute (`guestok`, `hostsallow`, ...) together with the same field under
  `options`, or with a non-`LEGACY_SHARE` purpose, is now a plan-time error
  (it was silently ignored).
- `truenas_replication_task`: `lifetime_value`/`lifetime_unit` read as null
  (not `0`/`""`) when unset; `lifetimes = []` and `properties_override = {}`
  are rejected at plan time.
- Times in `truenas_replication_task` (`schedule`/`restrict_schedule`
  begin/end), `truenas_periodic_snapshot_task` (`schedule` begin/end) and
  `truenas_cloudsync_task` (`bwlimit[].time`) must be zero-padded `HH:MM`
  (`"08:00"`, not `"8:00"`); the server pads them, so `"8:00"` failed apply.
- `truenas_kerberos_keytab`: import no longer reads the keytab into state.
  After importing a `file`-managed keytab, the next apply records `file` in
  place.
- `truenas_container` docs and examples: feeding the image data source's
  `latest_version` into a managed container replaces it on every new image
  build (the API cannot change a container's image in place); the examples now
  use `lifecycle { ignore_changes = [image] }`.
- **Breaking:** `truenas_dataset` and `truenas_zvol` on TrueNAS 26.0+: an
  `encryption_algorithm` other than `AES-256-GCM` is a plan error. 26.0
  ignored it and 27.0+ dropped it, so the apply failed with an inconsistent
  result and left a tainted resource.
- **Breaking:** `truenas_zvol`: changing `sparse` on an existing zvol is a plan
  error (it was accepted and ignored). Import now reads `sparse` from the zvol.
- **Breaking:** `truenas_filesystem_permissions` and `truenas_filesystem_acl`:
  `uid`/`gid = -1` is rejected at plan time (it always failed at apply); leave
  the attribute unset to keep the owner. `recursive` and `traverse` are now
  write-only (Terraform 1.11+): they are not stored in state, changing only
  them plans nothing, and they apply on the next change of mode, owner or
  entries.
- **Breaking:** `truenas_enclosure_label`: `label = ""` is rejected at plan
  time (it failed at apply). Destroy now restores an unset label instead of
  storing the enclosure name as a label.
- **Breaking:** `truenas_container`: removing `cpuset`, `inituser`, `initdir`
  or `initgroup` from the configuration now clears it on the server. Before,
  the old value stayed. A value set outside Terraform and not in the
  configuration is planned for removal.
- **Breaking:** `truenas_user`: `full_name` is required (TrueNAS always
  rejected a user without it, so those configurations failed at apply and now
  fail at plan). `webshare = true` on TrueNAS below 26.0 is a plan error (it
  was dropped and then failed the apply).
- **Breaking:** `truenas_iscsi_portal`: `listen[].port` is read-only. A config
  that sets it fails at plan time; set `listen_port` on `truenas_iscsi_global`
  instead. Before, any value other than the global port failed with
  "inconsistent result" and the matching value was ignored.
- **Breaking:** `truenas_nvmet_subsys`: `subnqn = ""` is a plan error. It was
  documented as "clear", but TrueNAS always derived a new NQN and every apply
  failed. Leave `subnqn` unset for the derived NQN, or set it explicitly.
- **Breaking:** `truenas_ftp_config`: `anonpath` without `onlyanonymous = true`
  is a plan error (TrueNAS discarded it and the apply failed).
- **Breaking:** `truenas_network_config`: `hosts` entries with surrounding
  whitespace and `domains` entries containing spaces are rejected at plan time
  (TrueNAS rewrote them).
- **Breaking:** `truenas_ntp_server.force`, `truenas_tunable.update_initramfs`
  and `truenas_ipmi_lan.apply_remote` are write-only (Terraform 1.11+). Import
  followed by plan no longer shows an update; for tunables that update re-ran
  the job and rebuilt the initramfs.
- **Breaking:** `truenas_service`: removing the resource (or changing `name`)
  no longer disables and stops the service. It is only removed from state.
- **Breaking:** `truenas_rsync_task`: `extra` entries that are empty or contain
  whitespace are rejected at plan time (they were split into several arguments
  and the apply failed). `validate_rpath` and `ssh_keyscan` are write-only
  (Terraform 1.11+); changing only them no longer updates the task.
- **Breaking:** `truenas_smb_share_acl`: `share_acl[].ae_who_str` is read-only
  (it could never be applied). Use `ae_who_sid` or `ae_who_id`.
- **Breaking:** the `truenas_periodic_snapshot_task`, `truenas_cronjob`,
  `truenas_init_shutdown_script`, `truenas_rsync_task`, `truenas_cloudsync_task`,
  `truenas_cloud_backup`, `truenas_static_route` and `truenas_ntp_server` data
  sources fail when a lookup matches more than one object. They silently
  returned the first match.
- `truenas_group`: `smb` left unset now takes the server default (`true`) instead
  of `false`, so a group created without `smb` is an SMB group, as in the
  TrueNAS UI and API.
- `truenas_api_key`: removing `expires_at` makes the key non-expiring again. An
  imported key with an expiry and no `expires_at` in config now plans clearing it.
- `truenas_kerberos_realm`: removing `primary_kdc` clears it. A realm whose
  `primary_kdc` was set outside the configuration now plans clearing it.
- `truenas_iscsi_extent` and `truenas_nvmet_subsys`: renaming updates in place.
  The extent keeps its serial, NAA and LUN mappings; the subsystem keeps its
  serial, subnqn, namespaces and host/port mappings. Before, a rename destroyed
  and recreated the object, which gave initiators a new disk identity.
- `truenas_iscsi_auth`: removing `peeruser`/`peersecret` turns mutual CHAP off
  and clears both on the server. A peer user set outside Terraform is cleared
  when the config has none.
- `truenas_nvmet_host`: removing `dhchap_key`/`dhchap_ctrl_key` turns DH-CHAP
  off on the server (the old key stayed active), and a key set outside
  Terraform is removed when the config has none. `dhchap_dhgroup = ""` clears
  the group.
- `truenas_smb_share` and `truenas_nfs_share`: removing an optional attribute
  (comment, ro, browsable, abe, enabled, audit, hostsallow, recyclebin,
  maproot/mapall, networks, ...) resets it to the server default. A share
  changed outside Terraform and not set in the config is reset on the next
  apply.
- `truenas_lxc_config`: an automatic `bridge` is reported as `"[AUTO]"` instead
  of null.
- `truenas_app`: `version = "latest"` is an install-time request; it does not
  upgrade the app later (the installed version is in `human_version`).
- `truenas_user`: `home_mode` is sent only when it changes. Changing
  `group_create` on an existing user shows a warning that it has no effect.
- `truenas_system_general`: UI setting changes (TLS protocols, ports,
  addresses, certificate, allowlist, HTTPS redirect) are now applied in the
  same apply by restarting the web server, which drops open UI and API
  connections. Before, they were only saved.
- `truenas_dataset` and `truenas_zvol`: setting `encryption` without
  `inherit_encryption` now means "this dataset decides". `encryption = true`
  under an encrypted parent works (it failed); `encryption = false` there fails
  with the TrueNAS error instead of creating an encrypted dataset.
- An API-key login that TrueNAS rejects is retried twice before it is reported
  as an invalid key (TrueNAS 25.10 can reject a valid key while busy).
- `truenas_vm` and `truenas_vm_device`/`truenas_container_device`: unset
  `machine_type`, `arch_type`, `cpuset` and `nodeset` read as `""` instead of
  null. Docs: `truenas_vm` `memory`/`min_memory` are in MiB, not bytes.

### Added
- `force_destroy` on `truenas_dataset` and `truenas_zvol` (default `false`).
  Changing it is a state-only update; existing state reads it as `false`, so
  upgrading plans no changes.
- `schedule.begin`/`schedule.end` on `truenas_periodic_snapshot_task` and
  `truenas_replication_task`.
- `dhchap_key_wo_version` and `dhchap_ctrl_key_wo_version` on
  `truenas_nvmet_host`: bump one to send a rotated DH-CHAP key. Computed
  `dhchap_key_set`/`dhchap_ctrl_key_set` show whether each key is set, also on
  the data source.
- `encryption_key_wo_version` on `truenas_replication_task` and
  `encryption_wo_version` on `truenas_cloudsync_task`: bump to send a changed
  write-only key, password or salt (a change alone was never sent). Also on the
  data sources.
- `mcp_enabled`, `mcp_allowed_groups` and `mcp_allow_write` on
  `truenas_webshare_config` and its data source (TrueNAS 28.0+; null below).
- `catalog_app` on the `truenas_app` data source.
- `naming_schema` filter on the `truenas_periodic_snapshot_task` data source,
  to pick one task when a dataset has several.
- `GZIP-2` to `GZIP-8` compression on `truenas_dataset` and `truenas_zvol`
  (TrueNAS 28.0+; older releases reject them).

### Fixed
- `truenas_periodic_snapshot_task`: leaving `enabled`/`allow_empty` unset now
  uses the server default (`true`). Before, the task was created disabled and
  never took a snapshot, with no error or diff.
- `truenas_smb_share`: a share created without `enabled`/`browsable` (and
  `ro`, `abe`, `comment`) was created disabled and hidden; unset values now take
  the server defaults and are not overwritten on update. Changing a flat
  attribute (`guestok`, `hostsallow`, `hostsdeny`, `recyclebin`, `streams`,
  `durablehandle`, `home`, `acl`, `timemachine`, `timemachine_quota`) on an
  existing share is now applied (it was ignored and the apply failed), and
  changing `purpose` works.
- `truenas_periodic_snapshot_task` and `truenas_replication_task`: an update no
  longer resets the schedule's begin/end window to 00:00-23:59.
- `truenas_periodic_snapshot_task`, `truenas_cloudsync_task` and
  `truenas_cloud_backup` data sources: reads no longer fail with a Value
  Conversion Error on `schedule`.
- `truenas_cloud_backup`: `schedule` can be omitted, as documented; every
  create failed without it.
- `truenas_replication_task`: removing `schedule`, `restrict_schedule`,
  `properties_override` or `lifetimes` from config now clears them, and
  retention can switch from CUSTOM to SOURCE/NONE by removing the lifetime
  fields.
- `truenas_certificate`: imported certificates with a PKCS#1 key (the
  `tls_private_key` default), a SEC1 EC key, a passphrase-protected key or a
  key without a trailing newline no longer fail with "inconsistent result" (the
  server re-encodes keys as PKCS#8; keys are now compared by key material).
- `truenas_dataset` with `type = "VOLUME"`: in-place updates no longer fail;
  `aclmode`/`atime`/`exec`/`snapdir` read as null for volumes.
- `truenas_iscsi_target`: a `groups` entry without `authmethod` now applies
  (server default NONE).
- `truenas_nvmet_namespace`: `device_type` is derived from `device_path` when
  omitted (create failed without it), and changing `device_path`/`device_type`
  on an enabled namespace works in place (it is disabled briefly, then
  re-enabled; device identity is kept).
- `truenas_kerberos_keytab` with a read-only admin key: the redacted
  `"********"` keytab is no longer planned as a change (the resource keeps its
  state value; the data source returns null).
- `terraform import` followed by a plan with the same configuration no longer
  replaces the object. Attributes the API does not return (create-time inputs)
  read back as null after import and forced a destroy/recreate; they are now
  recorded in place, and attributes the API does return are read back. Affected:
  - `truenas_dataset`: `share_type`, and upper-case `type`/`acltype` (combined
    with the old recursive delete, this could wipe a dataset's whole subtree);
  - `truenas_snapshot`: `recursive` (the point-in-time data was lost);
  - `truenas_keychain_ssh_keypair`: `generate` (a new key broke every
    connection using it);
  - `truenas_certificate`: `create_type`, `ec_curve`, `passphrase`,
    `digest_algorithm`, `acme_directory_uri`, `csr_id`, `tos`, `dns_mapping`
    (`create_type` is now derived on import);
  - `truenas_boot_environment`: `source`;
  - `truenas_container`: `image`, `idmap`;
  - `truenas_app`: `catalog_app` (now read back).
- `truenas_snapshot`: destroying a `recursive = true` snapshot now also deletes
  the child datasets' snapshots it created, instead of leaving them behind.
- `truenas_dataset`: `encrypted`, `key_format` and `locked` no longer show as
  "(known after apply)" on every update.
- Provider connection:
  - A connection drop while waiting on a TrueNAS job (certificate, app, pool,
    VM, ... create, update or delete) no longer fails the operation while the
    job finishes on the server, which left an object outside Terraform state.
  - With 16 or more operations in flight, a dropped connection could hang the
    run while re-authenticating. A run could also hang forever when TrueNAS
    rate-limited the login after a dropped connection.
  - The provider no longer waits forever for an answer that never comes: a
    call times out after 10 minutes (2 minutes for a login) and a dead
    connection is replaced.
  - A call made while the provider was re-authenticating could fail with "Not
    authenticated". A server that closes the connection during login is
    retried instead of failing configuration.
  - Operations started while TrueNAS restarts its web service wait up to about
    a minute for it to come back instead of failing with "not connected".
  - A response over 10 MiB (for example a pool with about 1000 datasets)
    dropped the connection and failed every operation in flight; the limit is
    256 MiB and an oversized response fails only its own call.
  - A TrueNAS API method missing on the connected release (for example after
    rolling back to an older boot environment) no longer makes Terraform
    silently drop the resource from state. A plain integer result is no longer
    mistaken for a job id.
  - Security: on TrueNAS 26.0+, the API-key login no longer falls back to
    sending the plain API key when the SCRAM probe is rate-limited.
  - When the provider runs in-process (acceptance tests, embedding) it no
    longer opens a new, never-closed TrueNAS session for every Terraform
    command, and idle clients no longer send keepalive logins that pushed the
    box over its login rate limit.
- `truenas_acl_template`: `who` entries work (TrueNAS crashed on them; the
  provider now sends the numeric id). A permission or flag bag may list only the
  true members, and import plans no change when the ACL means the same
  template.
- `truenas_acme_dns_authenticator`, `truenas_alert_service`: refresh and the
  data sources work with a read-only admin API key (the masked `********`
  values are no longer read as data; data sources report null). Any JSON
  spelling of `attributes` (heredoc etc.) no longer diffs on every plan when
  `attributes_secrets_wo` is used, and import plans no change.
- `truenas_api_key`: `expires_at` with a non-Z offset or fractional seconds no
  longer fails the apply.
- `truenas_app`: a refresh while Docker is stopped or restarting keeps apps in
  state with a warning instead of removing them; destroy fails with a clear
  error instead of forgetting an app it could not delete. Values the server adds
  inside `values` list items, heredoc or hand-formatted JSON `values`, and custom
  Compose YAML 1.1 values (`yes`, `off`, `0755`, `1:30`) no longer show drift on
  every plan. `version = "latest"` (the documented default) no longer fails the
  apply. A values or Compose update no longer shows `state`, `human_version` and
  `upgrade_available` as "(known after apply)".
- `truenas_app_registry`: a read-only admin key no longer stores `********` as
  the username (the data source reports null). Import followed by plan no longer
  shows a trailing-slash update on `uri`.
- `truenas_certificate`: `san` accepts IP addresses (bare or `IP:`) and
  `DNS:`-prefixed names, applies and imports cleanly; a bare IPv6 address is
  sent as `IP:<addr>` because TrueNAS 25.10 stored it as a wrong DNS name.
  `email` with upper-case domain letters no longer diffs. Removing
  `add_to_trusted_store` or `renew_days` (ACME) resets it to the default. The
  list resource no longer lists `truenas_default` and reports a CSR's
  `create_type`.
- `truenas_cloud_backup`: `description` no longer shows "(known after apply)"
  on updates; import plans no change for `attributes`.
- `truenas_cloudsync_credentials`: read-only admin sessions no longer
  see or record `********` as credentials. `url`/`endpoint` in
  `provider_config` compare as URLs (host case, default port, trailing slash),
  so they no longer diff forever; import plans no change.
- `truenas_cloudsync_task`: import plans no change for `attributes`.
- `truenas_container`, `truenas_vm`: a create whose start fails no longer leaves
  an untracked VM or container behind; it is saved as tainted and replaced on
  the next apply. `status` (and container `dataset`, `default_network`) no
  longer show "(known after apply)" on updates that do not start, stop or
  rename.
- `truenas_container_device`, `truenas_vm_device`: a NIC `mac` written in upper
  case no longer shows a change on every plan, and drift on a device no longer
  pulls every server default key into `attributes`. Removing a key from
  `attributes` is planned as a change (it was hidden). Import followed by plan
  is a no-op for a container device whose config sets fewer keys than the server
  reports. With a read-only API key, a `vm_device` DISPLAY password
  (`********`) is no longer read as a change (the data source reports null).
- `truenas_dataset`, `truenas_zvol`: growing a thick volume now grows its
  `refreservation` too (it stayed at the old size and the volume became partly
  thin), and updates send only changed properties. An update no longer writes an
  empty description to the zvol. `refreservation = 0` and `reservation = 0`
  apply (they failed with an inconsistent result), and a configured
  `refreservation` is honored at create on TrueNAS 25.10. `recordsize` is
  case-insensitive (`"1m"`); a byte count is rejected at plan time. `comments`
  reads as empty instead of `INHERIT` on 26.0. `acltype = "posix"` or `"off"`
  without `aclmode` works on 26.0. A zvol name with a space no longer waits for
  the wrong device path.
- `truenas_directoryservices`: changing a `configuration_*` block or
  `kerberos_realm` on an enabled service now disables, applies and re-enables
  it instead of failing. Importing an LDAP bind no longer plans a rebind; for an
  imported AD or IPA join, leave `credential` out of the configuration.
- `truenas_docker_config`: `address_pools[].base` with host bits (for example
  the documented `172.17.0.0/12`) no longer fails the apply on TrueNAS 28.0;
  `cidr_v6` spellings and `registry_mirrors[].url` trailing slashes no longer
  diff; mirror order on 25.10 no longer diffs.
- `truenas_failover_config`: adopting it on a non-HA system works; a real change
  there fails with a clear "not licensed for HA" error.
- `truenas_filesystem_acl`, `truenas_acl_template`: entries given by `who`
  converge and compare equal to the same entry by `id`. `acltype`, `uid` and
  `gid` no longer show "(known after apply)" on updates.
- `truenas_filesystem_permissions`: `mode = "755"` works (it failed with an
  inconsistent result). Import plans no change.
- `truenas_group`: an update no longer resets `smb`, `sudo_commands` or
  `sudo_commands_nopasswd` when they are not in the configuration. `users` order
  no longer matters, and users whose primary group is this group no longer show
  as drift.
- `truenas_ipmi_lan`: switching a channel to DHCP no longer fails with
  "inconsistent result"; a static address together with `dhcp = true` is a plan
  error.
- `truenas_iscsi_extent`: destroying an extent with `ro = true` resets the
  backing zvol's `readonly` to inherit (TrueNAS left it read-only). Create and
  update wait up to 60 seconds for a zvol device that does not exist yet, so a
  config naming the zvol as a literal string works on the first apply. Moving
  `disk` to another zvol and switching `type` between DISK and FILE apply in
  place (both failed with "inconsistent result" after the server had already
  changed). An `avail_threshold` set outside Terraform is no longer cleared by an
  unrelated update. New plan-time errors cover disk/path combinations TrueNAS
  would refuse or rewrite.
- `truenas_iscsi_portal`: reordering `listen` IPs no longer fails with
  "inconsistent result", and a new `listen` entry no longer plans its port as
  null.
- `truenas_iscsi_target`: `alias = ""` clears the alias (the apply failed), and
  unrelated updates no longer show `alias`/`mode` as "(known after apply)".
- `truenas_keychain_ssh_keypair`: a `private_key` without a final newline no
  longer fails the apply.
- `truenas_network_interface`: changing `lag_protocol` (for example LACP to
  FAILOVER) no longer fails with "inconsistent result" on `lacpdu_rate` and
  `xmit_hash_policy`. A PHYSICAL interface's `stp` reads as null instead of
  false.
- `truenas_nfs_config`: `servers = 0` (automatic) applies and reads back as 0;
  the data source also reports 0.
- `truenas_nfs_share`: `networks` accepts a bare IPv4 or IPv6 address (stored as
  /32 or /128), and import of a non-canonical CIDR plans no change.
- `truenas_nvmet_port`: changing an enabled port that has subsystems attached
  works while the NVMe-oF target runs. The port is disabled for the change and
  re-enabled; before, it failed with "Disable first to allow change".
- `truenas_replication_task`: `periodic_snapshot_tasks` may be listed in any
  order.
- `truenas_reporting_exporter`: removing an optional GRAPHITE setting resets it
  to the TrueNAS default.
- `truenas_resilver_config`: `begin`/`end` written as `"8:00"` (no leading zero)
  apply cleanly.
- `truenas_service`: starting or stopping a service failed on TrueNAS 26.0
  (`service.start` and `service.stop` require an options argument there). The
  provider now uses `service.control` on every release and reports failures as
  errors. A configuration without `enabled` no longer turns off the service's
  autostart.
- `truenas_smb_config`: a failed SMB service restart after TrueNAS saved the
  settings is a warning, not an error. `unixcharset` and `search_protocols` are
  validated at plan time; the same applies to FTP `tls_policy` and SSH
  `sftp_log_level`/`sftp_log_facility`.
- `truenas_smb_share`: the data source name lookup is case-insensitive (also
  `truenas_webshare`).
- `truenas_smb_share_acl`: a lower-case SID no longer diffs forever. Entries
  store the resolved `ae_who_sid`, `ae_who_id` and `ae_who_str`, and import plans
  no change whichever selector the config uses.
- `truenas_snmp_config`: an e-mail contact with upper-case domain letters no
  longer fails the apply on TrueNAS 28.0; `loglevel` is accepted on TrueNAS 27.x
  again (only 28.0+ rejects it).
- `truenas_static_route`: IPv6 routes, bare IPv4 destinations and dotted
  netmasks apply cleanly and import without a diff. The data source finds a route
  by any spelling of its destination.
- `truenas_system_general`: refresh and the data source work with a read-only
  admin API key (`ui_certificate` was redacted and failed to decode). Only
  configured attributes are sent, so an unrelated update no longer records a
  usage-collection opt-in. `ui_certificate = 0` is a plan error.
- `truenas_tn_connect_config`, `truenas_truecommand_config`: changing `enabled`
  no longer fails with "inconsistent result" on the status and enrollment
  fields. `truenas_truecommand_config` no longer stores or reports `********` as
  `api_key` with a read-only key, and moving from `api_key` to `api_key_wo` works.
- `truenas_user`: unchanged attributes no longer show "(known after apply)" on
  every update. Importing a user (smb users, `group_create`, `home_mode`) plans
  no change. `sshpubkey = file("~/.ssh/id_ed25519.pub")` (trailing newline) no
  longer fails the apply.
- `truenas_vm`: setting `cpu_model`, `machine_type`, `arch_type`, `cpuset`,
  `nodeset` or `command_line_args` to `""` (or `min_memory` to 0) clears the
  value; before, the apply failed with an inconsistent result.
- `truenas_vmware`: updates no longer fail with "inconsistent result" after a
  snapshot sync changed the state.
- Test coverage and CI checks were tightened.

## [1.5.24] - 2026-10-27

### Changed
- Test coverage only (no runtime behavior change): exercised ~115 previously
  untested resource attributes across the suite, and added enforcement so the
  attribute-coverage audit fails on any unexercised attribute that is not
  justified in-line (a bare ratchet entry now fails the build). Also added a
  live regression test (`TestAccNVMetPort_addrFamilyChange`) for the v1.5.23
  `nvmet_port.addr_adrfam` fix.

## [1.5.23] - 2026-10-27

### Fixed
- `truenas_ups_config`: switching `mode` (e.g. `MASTER` -> `SLAVE`) or changing
  the remote host no longer fails with "Provider produced inconsistent result
  after apply". The computed `complete_identifier` (`<identifier>@<host>:<port>`)
  was pinned with `UseStateForUnknown`, so the plan kept the old `...@localhost`
  while the server returned `...@<remotehost>`. It now recomputes on update.
- `truenas_nvmet_port`: `addr_adrfam` (the address family derived from
  `addr_traddr`) had the same stale-computed-value defect — changing
  `addr_traddr` across IPv4/IPv6 would have produced an inconsistent result. It
  now recomputes on update. (Same class as the `ups_config` fix.)

## [1.5.22] - 2026-10-27

### Fixed
- `truenas_dataset`: an update that changes only another field (e.g.
  `compression`) no longer writes an empty `org.freenas:description`
  (`comments`) as a LOCAL user property on datasets that have no description.
  An absent description reads back as a known `""` and `UseStateForUnknown`
  carried it into the plan, so the unchanged `""` was resent on every update —
  the same class as the quota fix in 1.5.21, for the `comments` field. The
  update now omits `comments` when it matches prior state; setting or clearing a
  description still applies. (#62)

## [1.5.21] - 2026-10-27

### Fixed
- `truenas_dataset`: an update that changes only another field (e.g. `comments`)
  no longer flips the `quota`, `refquota`, and `reservation` property sources
  from `DEFAULT`/`INHERITED` to `LOCAL`. These read back as a known value
  (`0` = unlimited) and `UseStateForUnknown` carries that into the plan, so the
  update resent the unchanged value, which TrueNAS records as a local property.
  The update now omits a quota field when it matches prior state; an explicit
  change — including a reset to `0` that clears a prior limit — still applies.
  (#61)

## [1.5.20] - 2026-10-27

### Fixed
- `truenas_certificate`: upgrading from a provider before `store_privatekey`
  (< 1.5.15) no longer plans to replace every certificate. The attribute's
  default (`true`) plus an unconditional `RequiresReplace` treated the
  pre-upgrade `null` as a change (`null -> true`), forcing a destroy/recreate —
  and, for a CSR, of the ACME certificate chained to it; with `prevent_destroy`
  the plan failed outright. Replacement now compares *effective* values (unset
  reads as the default `true`), so an upgrade records `true` in place. A real
  change (`true`<->`false`, or `null`->`false`) still replaces, since the key
  can't be added to or removed from an existing certificate. (regression from #49;
  reported and diagnosed in #59 by @filipegalo)
- `truenas_replication_task`: `transport` carried the same latent trap — a
  default (`LOCAL`) plus an unconditional `RequiresReplace`. It was not an
  active upgrade regression (the attribute has existed since the resource
  shipped, so no released version wrote a `null`), but a hand-edited or
  otherwise `null` `transport` state would have forced a destroy/recreate of
  the replication task. Replacement now compares *effective* values (unset
  reads as the default `LOCAL`); a real transport change still replaces, since
  the API can't change a task's transport in place.

## [1.5.19] - 2026-10-26

### Fixed
- `truenas_keychain_ssh_connection` / `truenas_keychain_ssh_keypair`: reading a
  credential with a session that lacks the `KEYCHAIN_CREDENTIAL` write role
  (e.g. a Readonly Admin API key) no longer crashes with `cannot unmarshal
  string into ... attributes`. TrueNAS redacts the whole `attributes` object to
  `"********"` for such sessions; the provider now detects that and fails with a
  clear diagnostic naming the role it needs, across the resource, data source,
  and list. (#57)
- `truenas_keychain_ssh_connection`: leaving `port`, `username`, or
  `connect_timeout` unset now applies the documented defaults (22, "root", 10)
  instead of creating the credential with `port: 0` / `connect_timeout: 0` /
  empty username, which broke SSH replication. The attributes now carry real
  schema defaults; existing connections stuck at 0 are healed to the defaults
  on the next apply. (#56)

### Added
- Three Terraform actions for one-off steps within an apply (Terraform 1.14+):
  - `truenas_cronjob_run` — run a cron job now (`cronjob.run`, a job); a
    disabled job runs too unless `skip_disabled = true`. Handy for a
    never-scheduled job that performs a one-off command (e.g. fetch a file).
  - `truenas_vm_start` — start a VM (`vm.start`); no-op when already running, so
    it is safe to trigger after each `truenas_vm_device` is created.
  - `truenas_vm_stop` — stop a VM (`vm.stop`, a job); no-op when already
    stopped, for a `before_destroy` trigger that stops the VM before its
    devices are removed.
  (#54)

## [1.5.18] - 2026-10-22

### Fixed
- `truenas_user`: creating a user without `home` (or any other unset optional
  attribute) no longer fails with `user_create.home: String should have at
  least 1 character`. `createPayload` now omits optional attributes left unset
  in the plan — as `updatePayload` already did — so TrueNAS applies its own
  defaults (e.g. `home` = `/var/empty`) instead of receiving a coerced empty
  value. (#53)

## [1.5.17] - 2026-10-21

### Security
- Built with Go 1.26.10, which fixes GO-2026-6809 (crypto/x509 distrusting
  compromised intermediate certificates). The provider reaches this code when
  verifying the TrueNAS endpoint's TLS certificate. Minimum Go to build from
  source is now 1.26.10.

### Fixed
- `truenas_cloudsync_credentials`: an S3-compatible credential using
  `provider_secrets_wo` with an `endpoint` written without a trailing slash no
  longer plans a perpetual `provider_config` update. TrueNAS returns the
  endpoint with a trailing slash; the write-only read path now keeps the
  configured value when it differs only by that slash, matching the
  non-write-only path's existing behavior. (#52)

## [1.5.16] - 2026-10-19

### Added
- `truenas_network_interface`: a PHYSICAL interface can now be managed, not just
  imported. It still cannot be created or deleted (the hardware exists
  independently of Terraform), but once imported its IP configuration
  (`ipv4_dhcp`, `ipv6_auto`, `aliases`, `mtu`, `description`) is updated like any
  other interface. Setting a BRIDGE/LINK_AGGREGATION/VLAN-only field on a
  PHYSICAL interface is rejected at plan time.

### Changed
- Security vulnerability reports now go to psirt@truenas.com (SECURITY.md).

## [1.5.15] - 2026-10-19

### Fixed
- `truenas_ipmi_lan`: a DHCP channel whose `ip_address_source` is reported as
  `use_dhcp` (TrueNAS 28.0) was misread as static, so managing it failed with
  "inconsistent result after apply" and every plan wanted to change it. DHCP is
  now recognized from any `ip_address_source` containing `dhcp` (covers `dhcp`,
  `DHCP`, `use_dhcp`), while `static` and `unspecified` remain non-DHCP.

### Added
- `truenas_certificate`: `store_privatekey` (default `true`). A generated CSR's
  private key is kept in state by default (unchanged behavior). Set it `false`
  when the CSR only feeds an on-box ACME certificate (via `csr_id`) and the key
  never needs to leave TrueNAS: the key stays on the box (`privatekey_path` is
  still set) and `privatekey` is null in state, on refresh, and on import. A
  null value reads as `true`, so upgrades show no diff; changing the value
  replaces the certificate; `false` is rejected for the imported create types.
  (#49)
- Write-only secret rotation. A write-only attribute is absent from the plan, so
  a rotated secret produced no diff and needed `terraform apply -replace`. A
  companion `<secret>_wo_version` integer now lets a bumped value drive an
  ordinary in-place update that re-sends the secret:
  `truenas_user.password`, `truenas_mail.pass`, `truenas_ipmi_lan.password`,
  `truenas_iscsi_auth.secret`/`peersecret`, `truenas_vmware.password`,
  `truenas_ups_config.monpwd`. These version fields are Optional, so existing
  configurations keep working unchanged. (#48)

### Changed
- `truenas_app_registry`: the registry credential is now the write-only
  `password_wo` with a required `password_wo_version`, replacing `password`, so a
  rotated token re-sends on an ordinary apply instead of `-replace`. **Breaking:**
  rename `password` to `password_wo` and add `password_wo_version`. (#48)

## [1.5.14] - 2026-10-15

### Fixed
- `truenas_user`: updating a user no longer clears its secondary groups when
  `groups` is left unmanaged (omitted from config). The v1.5.13 partial-update
  change compared coerced payload values, so an unknown `groups` became an
  explicit empty-list removal — on an imported administrator this stripped
  `builtin_administrators` and broke its API key. The update now diffs at the
  model level: a null/unknown field is never sent; an explicitly configured
  empty list still is. (regression from #43)
- `truenas_app_registry`: creating a registry with `uri = "https://ghcr.io"` no
  longer fails with "inconsistent result after apply". TrueNAS canonicalizes the
  URI with a trailing slash (`https://ghcr.io/`); the configured value is now
  kept when it differs only by that slash. (#47)
- `truenas_docker_config`: configuring an imported Docker instance with a
  changed or empty `pool` no longer fails with "inconsistent result after
  apply". The computed `dataset` is now re-planned when the pool changes and
  preserved when it does not (no perpetual diff). (#46)

## [1.5.13] - 2026-10-14

### Fixed
- `truenas_user`: updating the reserved administrator (and other constrained
  accounts) no longer fails. `user.update` now sends only the attributes that
  changed, so TrueNAS does not reject an unchanged non-`/mnt` `home` ("Path must
  start with /mnt/") or an immutable `group` ("cannot be changed") when you edit
  an unrelated field. (#43)
- `truenas_dataset` / `truenas_zvol`: ZFS properties set by a replication
  receive (source `RECEIVED`) are preserved on read instead of being treated as
  inherited, so importing a replicated/restored dataset or zvol no longer plans a
  spurious replacement. (#44)
- `truenas_filesystem_permissions` / `truenas_filesystem_acl`: permission and
  ACL changes are no longer silently dropped at Terraform's default parallelism.
  The provider serializes `filesystem.setperm` / `filesystem.setacl`, working
  around a TrueNAS 25.10 middleware bug where concurrent jobs report success but
  leave some paths unchanged. (#45)
- `truenas_container`: deleting a container, and the snapshot-task-run action,
  now wait for their TrueNAS job to finish. `container.delete` and
  `pool.snapshottask.run` became jobs on 28.0; the provider was not awaiting
  them, so a dependent step could run before the work completed. (#4)

### Changed
- Build and security: the Go toolchain is now 1.26.9 and `golang.org/x/net`
  is v0.60.0, clearing the HTTP/2 advisories flagged by govulncheck. **Building
  the provider from source now requires Go 1.26 or newer** (was 1.25).

## [1.5.12] - 2026-10-13

### Fixed
- `truenas_zvol`: creating a zvol and a resource that consumes its device in
  the same apply — an `truenas_iscsi_extent` (`disk = zvol/<name>`), an
  `truenas_nvmet_namespace`, or a VM DISK device — no longer fails with
  "Device '/dev/zvol/...' does not exist". `pool.dataset.create` returns before
  udev has created the zvol's device node, and under parallel creation that lag
  can be several seconds; zvol create now waits for the node to appear before
  returning, so dependents find it. (#40)
- The API client now reconnects before sending when its WebSocket has dropped,
  instead of failing a call with "not connected". Combined with a new keepalive
  (below), a connection that went idle no longer surfaces a transient error on
  the next operation.

### Changed
- The API client sends a periodic keepalive so TrueNAS does not close an idle
  session (observed after ~45-60s with no traffic). Long applies with quiet
  stretches — slow plans, think-time between resources — keep a live connection
  rather than reconnecting on the next call.

### Testing
- Added a parallel zvol + iSCSI extent acceptance test (the reporter's
  `for_each` shape) and a unit test for the device-settle wait; made the
  acceptance-test client retry rate-limited logins as the provider already
  does, so back-to-back runs no longer trip TrueNAS's login cap.

## [1.5.11] - 2026-10-06

### Fixed
- `truenas_dataset` / `truenas_zvol`: `compression = "ZSTD-FAST-1"` no longer
  fails with an inconsistent-result error after apply. ZFS stores the level-1
  fast tier as plain `zstd-fast`, so the value is now folded to that canonical
  form and reads back cleanly; every other level (`zstd-fast-10`, `zstd-5`,
  `gzip-9`, …) is unchanged.
- `truenas_dataset`: `acltype = "inherit"` now round-trips instead of failing
  with an inconsistent result. An inherited or default `acltype` reads back as
  `INHERIT` rather than resolving to the pool default (e.g. `posix`), matching
  the source-aware handling already used for `compression`.

### Testing
- Added an exhaustive value round-trip acceptance test
  (`internal/acctest`): for every value the TrueNAS API advertises as settable
  on an enum field, it applies a resource with that value and asserts the next
  plan is empty. This is the set-vs-read-back coverage behind the two fixes
  above; it runs across every creatable enum-bearing resource.

## [1.5.10] - 2026-10-06

### Documentation
- Regenerated the provider documentation so the Registry reflects the
  attributes added in 1.5.6–1.5.9 — the write-only secret attributes
  (`*_wo` / `*_wo_version`) and `truenas_zvol` encryption. No code changes;
  this release exists so the Registry's current docs match the shipped schema.

## [1.5.9] - 2026-10-06

### Added
- `truenas_zvol`: ZFS encryption support, matching `truenas_dataset` —
  `encryption`, `inherit_encryption`, `encryption_algorithm`,
  `encryption_generate_key`, write-only `encryption_passphrase` /
  `encryption_key`, and computed `key_format` / `locked`. Inherited encryption
  is reconciled on read, setting the encryption inputs on an imported zvol does
  not force replacement, `encryption` combined with `inherit_encryption = true`
  is rejected at plan time, and `encryption_algorithm` is not sent on TrueNAS
  27.0+ (removed there). Verified on 25.10, 26.0, and 28.0.

### Fixed
- `truenas_zvol`: `pool` no longer plans as "known after apply" on an in-place
  update (it derives from the RequiresReplace `name` and never changes) — parity
  with `truenas_dataset`.

## [1.5.8] - 2026-10-06

### Fixed
- `truenas_zvol` and `truenas_dataset`: setting `compression = "inherit"` failed
  with "Provider produced inconsistent result after apply" (the inherited value
  resolved to the parent's algorithm, e.g. `lz4`, instead of round-tripping as
  `inherit`). `compression` is now source-aware: it reports `inherit` when not
  set locally on the dataset/zvol, and the configured value round-trips. (#38)

## [1.5.7] - 2026-10-05

### Added
- `truenas_app`: `custom_compose_config_string_wo` (with
  `custom_compose_config_string_wo_version`) — a write-only overlay for the
  secret parts of a custom app's Compose. It is deep-merged into
  `custom_compose_config_string` when sending (including nested paths such as a
  service's `environment`) and never stored in state; on refresh the live
  Compose is projected onto only the keys in the base string, so the overlay's
  secret keys are not read back. Drift is still detected on the non-secret base.
  The plaintext `custom_compose_config_string` is unchanged. (#34)

## [1.5.6] - 2026-10-05

### Added
- Write-only alternatives that keep secrets out of state and saved plan files.
  Sensitive attributes are hidden from plan output but are still written to
  state; these new `*_wo` attributes (with a `*_wo_version` trigger) are read
  from configuration and never stored, and are not read back on refresh:
  `truenas_cloud_backup.password_wo` (#36), `truenas_cloudsync_credentials`
  `provider_secrets_wo` (merged over `provider_config`, #36),
  `truenas_acme_dns_authenticator.attributes_secrets_wo` (#37),
  `truenas_alert_service.attributes_secrets_wo`,
  `truenas_vm_device.attributes_secrets_wo`, `truenas_snmp_config.community_wo`,
  `truenas_truecommand_config.api_key_wo`, and `truenas_kerberos_keytab.file_wo`.
  The existing plaintext attributes keep working; set exactly one.

### Changed
- `truenas_certificate`: the private key for an ACME certificate is no longer
  stored in state (TrueNAS manages it; the certificate is referenced by id).
  CSR and imported certificates keep the private key, which the user needs. (#37)
- `truenas_system_advanced`: `anonstats_token` is now marked sensitive.

## [1.5.5] - 2026-10-05

### Changed
- `truenas_app`: `custom_compose_config_string` now detects drift for custom
  apps. It was write-only, so Compose edits made in the UI or via the API were
  invisible. On read it is reconciled from the live app configuration and
  compared semantically — formatting, comments, key order, and YAML-vs-JSON
  number spelling are not reported as drift, and the document round-trips
  (including on import). Large integers keep exact precision. The attribute is
  now marked sensitive: a Compose document may contain secrets, so it is not
  shown in plan or state output. Read failures are surfaced rather than treated
  as verified. (#34)

## [1.5.4] - 2026-10-03

### Changed
- `truenas_app`: `values` is now reconciled from the live app configuration on
  read, so configuration drift — a change made in the UI or via the API to a
  value you manage — is detected on the next plan. It was previously write-only
  and such drift was invisible. The live config is projected onto the keys you
  set: chart defaults you did not set and server-managed `ix_*` keys are not
  reported as drift. Note: a deployed app whose config has drifted from your
  Terraform configuration will show that drift on the first plan after
  upgrading. `custom_compose_config_string` (custom apps) remains write-only. (#33)

## [1.5.3] - 2026-10-02

### Fixed
- `truenas_dataset`: an existing dataset that inherits its encryption from the
  parent now reports `inherit_encryption` correctly on read (reconciled from the
  dataset's encryption root), so it round-trips and adding `inherit_encryption`
  to configuration no longer plans a spurious in-place update. (#32)
- `truenas_dataset`: setting `encryption` together with `inherit_encryption =
  true` is now rejected at plan time with a clear message, instead of failing
  during apply with "Provider produced inconsistent result after apply" — with
  inheritance the parent determines encryption, so an explicit `encryption`
  value is ambiguous. Remove `encryption`, or set `inherit_encryption = false`
  to manage encryption on the dataset. (#31)

## [1.5.2] - 2026-10-01

### Fixed
- `truenas_dataset`: an in-place update (e.g. changing `comments`) of a dataset
  created with `share_type` failed — `pool.dataset.update` rejects the
  create-only `share_type` field. It is no longer sent on update. (#25)
- `truenas_dataset`: an in-place update of a dataset created with
  `acltype = "posix"` could fail with an inconsistent-result error — resending
  the create-only `acltype` made the server set `aclmode`/`aclinherit` to
  `DISCARD`, changing an inherited value. `acltype` is no longer sent on
  update. (#26)
- `truenas_dataset`: updating a dataset in place no longer plans a replacement
  of resources that consume its `mountpoint` (such as `truenas_filesystem_acl`)
  — `mountpoint` and `pool` now keep their known values on update instead of
  becoming "known after apply". (#27)
- `truenas_app`: creating or updating an app no longer fails with "Provider
  produced inconsistent result after apply" when the app is still deploying —
  the provider now waits for the app to leave the transient `DEPLOYING` state
  before reading it back. (#28)
- `truenas_dataset`: importing an encrypted dataset and then setting
  `inherit_encryption` / `encryption_generate_key` in configuration no longer
  forces the dataset to be destroyed and recreated. (#29)
- `truenas_vm_device`: after importing a device, a plan no longer shows a
  spurious diff on `attributes` when the configuration already matches the
  device's live attributes. (#30)
- `truenas_snmp_config`: setting `loglevel` failed on TrueNAS 27.0 with
  `[EINVAL] snmp_update.loglevel: Extra inputs are not permitted` — 27.0 removed
  the field from `snmp.update`. It is no longer sent on 27.0+ (with a clear
  error if it is configured there) and is read back as null when absent; it
  continues to work on 25.10/26.0. Found by the full cross-version acceptance
  run.

### Added
- Test coverage auditors guarding the update/import lifecycle: a lifecycle-phase
  audit (every resource must exercise update and import), a create-vs-update
  `accepts` audit (a create-only API field mapping to a writable attribute must
  be `RequiresReplace` or stripped from the update payload), and an
  import-then-reapply acceptance helper that asserts an imported resource plans
  no changes. All six fixes above are covered by regression tests verified on
  TrueNAS 25.10, 26.0, and 27.0.

## [1.5.1] - 2026-09-29

### Fixed
- Data source reads for `truenas_user`, `truenas_cloudsync_task`, and
  `truenas_replication_task` failed with "mismatch between struct and object:
  Struct defines fields not found in object" — their data source models carried
  write-only fields absent from the data source schema (`home_mode` for user;
  `encryption_password` / `encryption_salt` for cloudsync; `encryption_key` for
  replication). `truenas_user` drops the stray field from its data source model;
  cloudsync and replication declare the fields as computed so the shared model
  matches. Adds a `truenas_user` data source acceptance test (verified on
  25.10, 26.0, 27.0) and a source guard (`TestDataSourceModelMatchesSchema`)
  that fails the build if any data source model has a field its schema omits.
  (#23)

## [1.5.0] - 2026-09-29

### Added
- `truenas_dataset`: encryption support at creation (#18) — `encryption`,
  `inherit_encryption`, `encryption_algorithm`, `encryption_generate_key`, and
  the write-only `encryption_passphrase` / `encryption_key`. The encryption
  state is read back through new computed `key_format` and `locked` attributes
  (alongside the existing `encrypted`). All encryption inputs are create-only:
  changing one recreates the dataset. Combined with the existing
  `truenas_dataset_lock` / `truenas_dataset_unlock` actions, this covers
  managing a dataset's encryption settings and lock state as code.
  `encryption_algorithm` is version-gated: TrueNAS 27.0 removed it from the
  create API (the algorithm is fixed server-side), so it is not sent there and
  is read back from the computed value. Verified live on 25.10.3.1, 26.0, and
  27.0 (passphrase and generated-key datasets).

### Fixed
- **Resource identity after update**: 81 resources declared an identity schema
  and set it on create/read/import but not on update, so any in-place update on
  a Terraform version that enforces resource identity failed with "The Terraform
  Provider unexpectedly returned no resource identity data after having no
  errors in the resource update" and left the resource tainted. Every affected
  resource's `Update` now sets its identity (mirroring its `Create`). A source
  guard (`TestResourceIdentitySetInUpdate`) fails the build if a new
  identity-bearing resource omits it, and a live regression test asserts the
  identity matches state after an update. (#20)
- `truenas_nfs_share`: a `networks` entry with host bits set (e.g.
  `192.168.100.10/24`) failed with "Provider produced inconsistent result after
  apply" because TrueNAS stores the network address (`192.168.100.0/24`). The
  `networks` elements now compare by network address, so the configured form is
  kept and the apply is consistent. (#13)
- `truenas_user`: creating a user with `smb = true` failed with "Provider
  produced inconsistent result after apply — .groups: new element … has
  appeared" because TrueNAS auto-adds the `builtin_users` group. Server-managed
  auxiliary groups the configuration did not request are now reconciled out of
  `groups`, so the apply is consistent; a group the configuration lists
  explicitly is still kept. (#14)

## [1.4.3] - 2026-09-29

### Fixed
- `truenas_certificate`: setting `digest_algorithm` on a server-generated
  certificate or CSR (`create_type = CERTIFICATE_CREATE_CSR`) failed the apply
  with "Provider produced inconsistent result after apply" — the API accepts
  `digest_algorithm` as a generation input but returns null for a CSR, and the
  read overwrote the configured value with that null. The read now keeps the
  configured value when the API omits it (and still reflects the API's value for
  signed certificates). Found by full-surface acceptance testing.
- `truenas_zvol`: setting `volblocksize` always failed create — the value was
  sent as an integer byte count, but `pool.dataset.create` requires a string
  enum (`"512"`, `"1K"` … `"128K"`). It is now converted, so `volblocksize`
  works.
- `truenas_zvol`: `sync` and `dedup` came back lower-cased on import (`ON` →
  `on`), causing an ImportStateVerify / plan mismatch against an upper-case
  config. They are now read from the API's source-aware `value` field (the
  canonical upper-case form), matching how `checksum` already worked.

### Removed
- `truenas_zvol`: the `special_small_block_size` attribute. `special_small_blocks`
  is a filesystem-only ZFS property; setting it on a volume always failed with
  "does not apply to datasets of this type", so the attribute was non-functional.
  (It remains on `truenas_dataset`, where it applies.)

## [1.4.2] - 2026-09-29

### Fixed
- `truenas_vm`: every in-place update failed with
  `[EINVAL] vm_update.bootloader_ovmf: Extra inputs are not permitted` /
  `enable_secure_boot: Extra inputs are not permitted`. These two attributes are
  accepted by `vm.create` but rejected by `vm.update`; the resource sent the
  same payload for both, so any change to a VM (memory, cores, autostart, …)
  was rejected and could not be applied. They are now dropped from the update
  payload and marked create-only (changing either recreates the VM). Verified
  end-to-end on 27.0: create with the full attribute set, update a subset, and
  attach disk/NIC/display devices, all with no plan drift.

## [1.4.1] - 2026-09-29

### Added
- Eight more **Terraform Actions** for dataset and VM operations that had no
  provider surface: `truenas_dataset_lock` / `truenas_dataset_unlock`
  (encrypted-dataset lock/unlock; unlock takes a passphrase or hex key),
  `truenas_dataset_promote` (promote a clone), `truenas_dataset_rename`,
  `truenas_dataset_set_quota` (user/group/dataset quotas), `truenas_vm_clone`,
  `truenas_vm_restart`, and `truenas_vm_reset` (`vm_reset` requires TrueNAS
  27.0+ and is version-gated). Verified end-to-end through a Terraform
  `action_trigger` on 25.10.3.1 and 27.0. `truenas_dataset_rename` needs
  `force = true` (TrueNAS performs no safety checks on a rename and refuses
  without it); its documentation says so.

## [1.4.0] - 2026-09-28

### Added
- Five snapshot **Terraform Actions** (Terraform 1.14+) covering the
  `pool.snapshot.*` operations the provider didn't expose:
  `truenas_snapshot_rollback` (revert a dataset to a snapshot),
  `truenas_snapshot_clone` (clone a snapshot into a new dataset),
  `truenas_snapshot_hold` / `truenas_snapshot_release` (deletion holds), and
  `truenas_snapshot_rename`. Live-verified against the API on TrueNAS 25.10.3.1.
- `truenas_pool`: `deduplication` and `checksum` — set the pool's root-dataset
  ZFS properties at creation (also on the data source). `pool.query` returns
  null for them, so they are read back source-aware from the pool's root dataset
  (`pool.dataset.get_instance`), and changes are applied to the root dataset via
  `pool.dataset.update`. (Not redundant with `truenas_dataset` — the root
  dataset is created by the pool and isn't independently manageable without
  import.) (coverage audit)

## [1.3.1] - 2026-09-28

### Fixed
- `truenas_user`: the `webshare` attribute added in v1.3.0 was sent
  unconditionally, but the field only exists on TrueNAS 26.0+. On 25.10 this
  made every `user.create`/`user.update` fail with "Extra inputs are not
  permitted", breaking the resource entirely. `webshare` is now version-gated:
  it is dropped from the payload below TrueNAS 26.0, so `truenas_user` works on
  25.10 again (setting `webshare` there has no effect; the attribute
  documents the 26.0 requirement). Live-verified on 25.10.3.1, 26.0, and 27.0.

## [1.3.0] - 2026-09-28

### Added
- `truenas_cloudsync_task`: `transfers` (parallel file transfers), `follow_symlinks`,
  and `create_empty_src_dirs` (also on the data source). The crypt group
  (`encryption`/`filename_encryption` with write-only `encryption_password`/`salt`)
  and `bwlimit` (nested) remain to be modeled. (GH coverage audit)
- `truenas_replication_task`: eight send-stream and behaviour options —
  `compressed`, `embed`, `large_block` (ZFS send `-c`/`-e`/`-L`),
  `allow_from_scratch`, `hold_pending_snapshots`, `only_matching_schedule`,
  `logging_level`, and `properties_exclude` (also on the data source). The
  encryption group (`encryption`/`encryption_key`/…) and the nested
  `restrict_schedule`/`lifetimes`/`properties_override` remain to be modeled.
  (GH coverage audit)
- `truenas_group`: `users` — the list of user IDs (`truenas_user.id`) that are
  members of the group (also on the data source). Omitting it leaves existing
  membership unchanged; it is guarded so an unset value never wipes members.
  (GH coverage audit)
- `truenas_user`: `webshare` (grant web-file-share access; read back and
  drift-detected) and `home_mode` (octal home-directory permission mode). The
  API accepts `home_mode` but never returns it, so it is modeled as a
  write-only attribute — it is applied on create/update but not read back or
  drift-detected. (GH coverage audit)
- `truenas_vm`: thirteen hardware/boot/CPU options — `machine_type`,
  `arch_type`, `bootloader_ovmf`, `command_line_args`, `cpuset`, `nodeset`,
  `enable_secure_boot`, `trusted_platform_module`, `pin_vcpus`, `hide_from_msr`,
  `hyperv_enlightenments`, `enable_cpu_topology_extension`, and
  `suspend_on_snapshot` (also on the data source). These are plain
  Optional+Computed settings. TrueNAS enforces cross-field rules server-side
  (e.g. `arch_type` is required with `machine_type`; `enable_secure_boot` needs
  a compatible `machine_type`; `cpuset` must cover the vCPU count for
  `pin_vcpus`), surfaced as apply-time errors. (GH-16)
- `truenas_zvol`: seven ZFS tuning properties applicable to volumes —
  `checksum`, `readonly`, `snapdev`, `copies`, `special_small_block_size`,
  `reservation`, and `refreservation` (also on the data source), using the same
  source-aware read as `truenas_dataset` (null when inherited/default).
  Filesystem-only properties (recordsize, atime, exec, snapdir, aclmode, quota)
  are intentionally excluded — they do not apply to a block device. (GH-16)
- `truenas_dataset`: twelve ZFS tuning properties — `aclmode`, `atime`, `exec`,
  `readonly`, `sync`, `checksum`, `snapdir`, `dedup`, `recordsize`, `copies`,
  `special_small_block_size`, and `refreservation` (also exposed as computed
  attributes on the data source). Each is source-aware: it reads back null when
  the property is inherited from the parent or left at its ZFS default, so an
  inherited value is never written into state and re-sent, and an apply cannot
  silently convert an inherited property into a local one. (`sync`/`dedup` match
  the existing `truenas_zvol` attribute names.) Note: because an inherited
  property reads back as unset, reverting a locally-set value to inherited
  cannot be expressed by removing it from the configuration — change it out of
  band and refresh. (GH-16)
- `truenas_dataset`: `xattr` (extended-attribute storage mode: SA / ON / OFF),
  exposed **read-only** (also on the data source). TrueNAS returns it from
  `get_instance` but does not accept it in the writable `create`/`update` API
  (verified live on 25.10 and 27.0), so it can be read and drift-observed but
  not set. With this, the original dataset ZFS-property request is fully
  addressed — the other twelve are writable above. (GH-16)

## [1.2.1] - 2026-09-28

### Added
- `truenas_smb_share`: plan-time validation now rejects an `options` field that
  is not valid for the share's `purpose` (e.g. `recyclebin` on a
  `TIMEMACHINE_SHARE`), pointing at the offending attribute and listing the
  valid options for that purpose. Previously such a field was silently dropped.
  (GH-21 follow-up)

### Fixed
- `truenas_smb_share` **data source**: now exposes the `options` object, matching
  the resource. Previously the data source carried only the flat legacy
  attributes, so purpose-specific settings (e.g. a `TIMEMACHINE_SHARE`'s
  `auto_dataset_creation`) could not be read for a share not managed by the same
  configuration. (GH-21 follow-up)

## [1.2.0] - 2026-09-28

### Added
- `truenas_smb_share_acl`: new resource (and matching data source) managing an
  SMB share's share-level ACL via `sharing.smb.setacl` / `getacl`, keyed by
  `share_name`. Each entry sets `ae_perm` (FULL/CHANGE/READ), `ae_type`
  (ALLOWED/DENIED) and one principal selector — `ae_who_sid`, `ae_who_id`
  (`{id_type, id}`), or `ae_who_str`. Follows the same write-what-you-said
  modeling as `truenas_filesystem_acl` (the server resolves the other principal
  selectors on write, but only what you configured is kept in state, so there is
  no spurious drift). `terraform destroy` resets the share ACL to the TrueNAS
  default (`everyone@ FULL ALLOWED`) with a warning, since a share always has a
  share ACL. This closes the last SMB API coverage gap — share-level ACLs were
  previously unmanageable by the provider.
- `truenas_smb_share`: a typed `options` object exposing the full
  purpose-specific SMB settings (the discriminated `options` union on TrueNAS
  26.0+/27.0), for **every** purpose — e.g. `TIMEMACHINE_SHARE`'s
  `auto_dataset_creation` / `auto_snapshot` / `dataset_naming_schema`,
  `DEFAULT_SHARE`/`MULTIPROTOCOL_SHARE`/etc. `hostsallow` / `hostsdeny` /
  `aapl_name_mangling`, `TIME_LOCKED_SHARE`'s `grace_period`,
  `PRIVATE_DATASETS_SHARE`'s `auto_quota`, and `EXTERNAL_SHARE`'s `remote_path`.
  Only the fields valid for the chosen `purpose` are sent; the rest read back
  null. The flat legacy attributes continue to work for `LEGACY_SHARE` and are
  used as a fallback when the matching `options` field is unset. (GH-21)

### Fixed
- `truenas_smb_share`: `options` are now read back for **all** purposes, so
  drift in purpose-specific settings is detected instead of being invisible,
  and `Create`/`Update` no longer overwrite `options` with just the purpose —
  which could silently reset settings such as a Time Machine share's
  `auto_dataset_creation` on an unrelated apply. (GH-21)

## [1.1.0] - 2026-09-23

### Added
- **Terraform Actions** (Terraform 1.14+): trigger operational TrueNAS jobs from
  Terraform. Nine actions — `truenas_scrub_run`, `truenas_replication_run`,
  `truenas_cloudsync_run`, `truenas_snapshot_task_run`, `truenas_service_control`
  (verb START/STOP/RESTART/RELOAD), `truenas_app_start`, `truenas_app_stop`,
  `truenas_app_redeploy`, and `truenas_ui_restart`. Job-backed actions take an
  optional `wait` (default `true`); set `wait = false` to start the job and
  return immediately instead of blocking until it completes.
  `truenas_service_control` requires TrueNAS 26.0+.
- **List resources / `terraform query`** (Terraform 1.14+): every resource can
  be enumerated to discover objects that already exist on a TrueNAS system,
  independent of Terraform state — the discovery half of the import story. See
  `examples/list/` (including `discover-all.tfquery.hcl`, a full-system
  inventory).
- **Resource Identity** (Terraform 1.12+): every resource now has an identity
  schema and supports identity-based import, e.g.
  `import { to = truenas_pool.tank, identity = { id = 1 } }`. String-id import
  (`terraform import`) continues to work unchanged.

## [1.0.11] - 2026-09-21

### Changed
- `truenas_pool`: the provider now **refuses to ever plan a pool
  destroy/recreate** from a configuration change. `name` and `topology` are no
  longer `RequiresReplace`; instead a post-create change to either is rejected
  at plan time with an actionable error, because replacing a ZFS pool destroys
  all of its data and is essentially never a valid automatic outcome (the same
  stance as AWS `deletion_protection`/`force_destroy` and Terraform's
  `prevent_destroy`). A genuine topology change (grow, disk replace,
  add/remove cache/log/spare) is made in TrueNAS/`zpool` and reconciled with
  `terraform apply -refresh-only`; a deliberate teardown is still `terraform
  destroy`. Adding `lifecycle { prevent_destroy = true }` to pool resources is
  recommended as defense-in-depth (now shown in the example).

### Fixed
- `truenas_pool`: a pool with a **physically removed disk** — a pulled or failed
  data member, or a removed cache/log device — no longer plans a
  destroy/recreate. `pool.query` reports a `REMOVED`/`UNAVAIL` device with
  `disk`/`device` null (and the disk drops out of `disk.query`), but still
  carries an `unavail_disk` record with the disk's stable serial. The provider
  now recovers the member identity from that serial, so a serial-pinned config
  matches the removed member and the degraded pool plans no change. Verified
  live (member pulled from a mirror, pool imported, plans "No changes").
  Complements the hot-spare-activation fix in v1.0.10.

## [1.0.10] - 2026-09-21

### Fixed
- `truenas_pool`: a pool that has gone **degraded with a hot spare active** no
  longer plans a destroy/recreate. When a spare steps in for a faulted member,
  `pool.query` nests a `SPARE` vdev (original faulted disk + spare) inside the
  data vdev; the provider read the mirror's members as `[disk, ""]`, which
  differed from the configured membership and — because `topology` is
  `RequiresReplace` — planned a destroy/recreate of a degraded pool (a
  data-loss hazard). A nested `SPARE`/`REPLACING` child is now represented by
  its original member, so a degraded, spare-covered pool reads back with its
  configured membership and plans no change. Verified live: a real hot-spare
  activation on physical disks, imported with a serial-pinned config, plans
  "No changes."

## [1.0.9] - 2026-09-21

### Fixed
- `truenas_pool`: a pool no longer plans a destroy/recreate when a disk's
  kernel device name (`sdX`) changes across a reboot, and no longer perpetually
  diffs on the vdev `type` spelling (issue #9). Two root causes:
  - Topology disks could only be named by the volatile `sdX` device name, so a
    reboot renumber made `RequiresReplace` fire. `disks` now accepts a disk
    named by its stable **serial** (recommended), its TrueNAS identifier, a
    `/dev/disk/by-id` path, or an `sdX` name; at plan time the provider resolves
    the configured name and the one in state (via `disk.query`) to the same
    physical disk and suppresses the diff, so a config that pins disks by serial
    is renumber-proof. State reflects the live device name; the stability is in
    the plan, not a rewritten state. Existing `sdX` configs keep working.
  - A single-disk vdev read back as `type = "DISK"` but written in config as
    `"STRIPE"` (or vice-versa) perpetually diffed; `"DISK"` is now accepted as
    an alias for `"STRIPE"`. Computed pool attributes also carry
    `UseStateForUnknown` so a no-op plan no longer shows a spurious in-place
    update. Verified live end-to-end (create by serial, re-plan by sdX +
    `DISK` as a no-op, import) on real disks.

## [1.0.8] - 2026-09-19

### Documentation
- Swept every resource example that consumes a dataset to reference the dataset
  resource rather than hardcoding its path or name, so a single `terraform
  apply` that manages the dataset and its consumers orders them correctly
  instead of racing (a hardcoded value gives Terraform no dependency edge and
  fails with a "path/parent not found" error on the first apply, succeeding
  only on the second). Path consumers (`truenas_filesystem_permissions`,
  `truenas_filesystem_acl`, `truenas_webshare`, `truenas_rsync_task`,
  `truenas_cloudsync_task`, `truenas_cloud_backup`) now use
  `truenas_dataset.<name>.mountpoint`; dataset-name consumers
  (`truenas_periodic_snapshot_task`, `truenas_snapshot`,
  `truenas_replication_task`, `truenas_vmware`) use `truenas_dataset.<name>.name`.
- Regenerated the `truenas_dataset` and `truenas_pool` reference docs, which
  v1.0.7 shipped without regenerating after their examples changed.

## [1.0.7] - 2026-09-19

### Added
- Attribute-coverage fill from a live-API field audit:
  - `truenas_smb_share`: nested `audit` block (`enable`, `watch_list`,
    `ignore_list`) for per-share audit logging.
  - `truenas_nfs_share`: `security` (SYS/KRB5/KRB5I/KRB5P) and
    `expose_snapshots`.
  - `truenas_iscsi_extent`: `filesize` for FILE-type extents.
  - `truenas_iscsi_target`: nested `iscsi_parameters` block (`queued_commands`).
- `truenas_replication_task`: SSH+NETCAT transport. `transport` now accepts
  `"SSH+NETCAT"` (unencrypted data channel over a netcat connection, authenticated
  over SSH) alongside the new `netcat_active_side`,
  `netcat_active_side_listen_address`, `netcat_active_side_port_min`,
  `netcat_active_side_port_max`, and `netcat_passive_side_connect_address`
  attributes.
- `truenas_nfs_share`: `mapall_user` and `mapall_group` attributes, mapping all
  NFS clients to a given user/group (mutually exclusive with `maproot_*`).
- Release, CI, and governance scaffolding: MPL-2.0 `LICENSE`, GoReleaser
  release pipeline and Terraform Registry manifest, GitHub Actions
  (build/vet/gofmt/lint/unit-test/docs-check/license-header-check on PRs;
  signed release on tags; manual self-hosted acceptance run), `SECURITY.md`,
  `CONTRIBUTING.md`, `CODE_OF_CONDUCT.md`, and this changelog.
- SPDX license headers (`MPL-2.0`, TrueNAS) on all Go source files,
  with a `.copywrite.hcl` config and a CI check enforcing them.
- Supply-chain and governance files: `.github/CODEOWNERS`,
  `.github/dependabot.yml` (Go modules and Actions), issue templates, and a
  pull-request template.
- `VERSIONING.md`: the semantic-versioning, TrueNAS-release-compatibility,
  state-migration, and deprecation policy.

### Security
- Marked the SNMP `community` string and the VM device `attributes` blob
  (which can carry a DISPLAY console password) `Sensitive`, so neither
  appears in plan output or unmasked state.
- Documented that `insecure = true` also weakens authentication (an
  intercepting peer can force the plaintext-key fallback that SCRAM
  otherwise prevents).

### Documentation
- `truenas_pool` / `truenas_dataset` examples: when a configuration manages a
  pool and datasets together, the dataset name now references the pool
  (`name = "${truenas_pool.tank.name}/media"`) so Terraform orders the pool
  before its datasets instead of racing them (a hardcoded name gives no
  dependency edge and fails with a parent-not-found error on the first apply,
  succeeding only on the second). Also corrects the `truenas_pool` example's
  `topology` to the nested-attribute assignment form (`topology = { ... }`),
  which the block form (`topology { ... }`) is not valid for.

### Fixed
- `truenas_ipmi_lan`: reading a statically-addressed BMC LAN channel back right
  after a change no longer produces a spurious perpetual diff. The BMC LAN
  controller flaps `ip_address`/`subnet_mask` through `0.0.0.0` (under both a
  `static` and an `unspecified` source) for 10–15s while it settles after any
  `ipmi.lan.update`; the resource's Read and Import now wait out that transient
  when the channel is a configured static address, converging on any settled
  non-zero read (so a genuine out-of-band change is still detected as drift).
  Verified live end-to-end (apply + refresh + import) on a physical BMC.
- `truenas_network_config`: create/update no longer fails on a box that leaves
  `ipv6gateway` or a `nameserver2`/`nameserver3` slot empty (the common case).
  Empty gateway/nameserver fields were sent as JSON `null`, which TrueNAS
  rejects (`[EINVAL] ... Input should be ''`); they are now sent as `""`.
  Verified live (hostname set/restore) on a disposable box.
- `truenas_cloudsync_credentials`: a custom S3 `endpoint` (MinIO, SeaweedFS,
  Wasabi, Backblaze, and any other S3-compatible provider) no longer causes a
  perpetual diff. TrueNAS appends a trailing slash to the endpoint on
  read-back; the drift check now treats a trailing-slash-only difference as
  server normalization rather than a change. Verified live against a local
  S3-compatible endpoint.
- `truenas_pool`: pool creation and lifecycle now work end-to-end (verified on
  live drives). Fixes a cascade of bugs, none previously covered by a live
  create test:
  - a "Value Conversion Error" crash when a config omitted the `log` vdev
    (topology vdev lists now hold null/unknown).
  - `pool.create` payload mismatches: `autotrim` isn't a create field (now
    applied via a follow-up update), the topology spares key is `spares` (not
    `spare`), and cache vdevs use `type = "STRIPE"`.
  - deletion used a nonexistent `pool.delete` (now `pool.export` with
    `destroy`), and import failed for the numeric id (now imports by id or
    name).
  - reading a single-disk cache/log/spare vdev back (device is reported at the
    vdev top level with empty children; single-disk log normalizes
    `DISK`→`STRIPE`).

<!--
Release process:
1. Move the Unreleased entries under a new "## [X.Y.Z] - YYYY-MM-DD" heading.
2. Commit, then tag: git tag vX.Y.Z && git push origin vX.Y.Z
3. The release workflow builds, signs, and publishes the archives the
   Terraform Registry ingests. The GitHub release notes are the
   "## [X.Y.Z]" section above (scripts/release-notes.sh); the release fails
   when that section is missing or empty.
-->
