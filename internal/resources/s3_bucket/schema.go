// Copyright TrueNAS 2026
// SPDX-License-Identifier: MPL-2.0

package s3_bucket

import (
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/truenas/terraform-provider-truenas/internal/planmod"
)

// bucketNamePattern is the server's own check; the 3-63 length and the
// "no adjacent dots, not an IP address" rules are enforced server-side.
var bucketNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*[a-z0-9]$`)

func resourceSchema() schema.Schema {
	return schema.Schema{
		Description: "Manages a TrueNAS S3 bucket (sharing.s3; TrueNAS 27.0 and later): a bucket the TrueNAS S3 service " +
			"serves from a ZFS dataset. With the default BUCKET layout TrueNAS creates the dataset (it must not exist " +
			"beforehand) and keeps objects under its s3data directory; with the DATASET layout an existing dataset's " +
			"contents are served read-only as objects. Destroying the resource deregisters the bucket only: the dataset " +
			"and every object in it stay on TrueNAS (set recover_existing = true to register such a dataset again). " +
			"Versioning, object lock, snapshot versions and per-bucket audit are licensed TrueNAS features. See the " +
			"\"S3 state backend\" and \"Data Safety\" guides.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				Computed:      true,
				Description:   "Numeric identifier of the bucket.",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required: true,
				Description: "Bucket name: 3 to 63 lowercase letters, digits, dots and hyphens, starting and ending with a " +
					"letter or digit, no adjacent dots, not an IP address. Renamed in place.",
				Validators: []validator.String{
					stringvalidator.LengthBetween(3, 63),
					stringvalidator.RegexMatches(bucketNamePattern, "must be lowercase letters, digits, dots and hyphens, starting and ending with a letter or digit"),
				},
			},
			"dataset": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "ZFS dataset of the bucket, e.g. tank/s3/media. BUCKET layout: TrueNAS creates it with the " +
					"properties the S3 service needs, so it must not exist yet; when omitted it is created under the S3 " +
					"service's managed_root_dataset (truenas_s3_config) with the bucket's name. DATASET layout: required, " +
					"an existing mounted dataset not used by another bucket. Create-only: changing it registers a new bucket " +
					"on the new dataset and deregisters the old one, whose data stays in place.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					planmod.ReplaceFromKnownString(),
				},
			},
			"layout": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "BUCKET (default): a conventional bucket, writable through S3, objects stored under the dataset's " +
					"s3data directory. DATASET: the whole dataset's contents are served as objects, read-only through S3, " +
					"for S3 access to data shared another way (SMB, NFS); versioning, object lock and snapshot versions " +
					"are not available. Create-only.",
				Validators: []validator.String{stringvalidator.OneOf(layouts...)},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					planmod.ReplaceFromKnownString(),
				},
			},
			"owner": schema.StringAttribute{
				Required: true,
				Description: "Account that owns the bucket: it bypasses the grants, owns the s3data directory and, under " +
					"BUCKET_OWNER_ENFORCED, every object. May not be root. Changed in place.",
			},
			"owner_uid": schema.Int64Attribute{
				Computed:    true,
				Description: "uid of the owner account.",
			},
			"enabled": schema.BoolAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "Whether the bucket is served. Default true; changing it reloads the S3 service.",
				PlanModifiers: []planmodifier.Bool{planmod.ResetWhenUnsetBool(true)},
			},
			"grants": schema.ListNestedAttribute{
				Optional: true,
				Computed: true,
				Description: "Who may access the bucket and how, beyond its owner. The list replaces the current one. " +
					"Default none; removing it from the configuration clears the grants.",
				PlanModifiers: []planmodifier.List{planmod.ResetWhenUnsetList(types.ListValueMust(grantObjectType, []attr.Value{}))},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"principal_type": schema.StringAttribute{
							Required:    true,
							Description: "USER, GROUP or EVERYONE (everyone with a valid access key).",
							Validators:  []validator.String{stringvalidator.OneOf(principalTypes...)},
						},
						"xid": schema.Int64Attribute{
							Optional:    true,
							Description: "uid of the user or gid of the group. Required for USER and GROUP, forbidden for EVERYONE.",
						},
						"access": schema.StringAttribute{
							Optional: true,
							Description: "Access level: READONLY, WRITEONLY, READWRITE, or DENY (refuses every operation and outranks " +
								"the bucket owner). Exactly one of access and actions.",
							Validators: []validator.String{
								stringvalidator.OneOf(grantAccesses...),
								stringvalidator.ExactlyOneOf(path.MatchRelative().AtParent().AtName("actions")),
							},
						},
						"actions": schema.ListAttribute{
							Optional:    true,
							ElementType: types.StringType,
							Description: "Individual S3 actions the grant allows (TrueNAS 28.0 and later), e.g. [\"GetObject\", \"ListBucket\"], " +
								"instead of an access level. Exactly one of access and actions.",
							Validators: []validator.List{
								listvalidator.SizeAtLeast(1),
								listvalidator.ValueStringsAre(stringvalidator.OneOf(grantActions...)),
							},
						},
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "Name of the user or group, resolved by TrueNAS; empty for EVERYONE.",
						},
					},
				},
			},
			"permissions_model": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "S3: access is decided by the grants and (unless object_ownership is BUCKET_OWNER_ENFORCED) object " +
					"ACLs; filesystem ACLs are not evaluated. MULTIPROTOCOL: filesystem ACLs are enforced as well, and " +
					"object_ownership is always OBJECT_WRITER with S3 ACLs disabled. Default S3 for the BUCKET layout, " +
					"MULTIPROTOCOL for DATASET; removing it from the configuration after having set it returns to that " +
					"default (an imported bucket keeps its value). Changing it restarts the S3 service.",
				Validators: []validator.String{stringvalidator.OneOf(permissionsModels...)},
			},
			"object_ownership": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "BUCKET_OWNER_ENFORCED (default): ACLs disabled, the owner owns every object, access comes from the " +
					"grants. BUCKET_OWNER_PREFERRED: the owner takes objects written with the bucket-owner-full-control " +
					"canned ACL, others keep theirs. OBJECT_WRITER: the writing account owns its objects and may grant " +
					"access through ACLs. A MULTIPROTOCOL bucket is always OBJECT_WRITER (the only value accepted there). " +
					"Removing it from the configuration after having set it returns to the default, as does moving " +
					"permissions_model off MULTIPROTOCOL with object_ownership unset (the stored OBJECT_WRITER fold would " +
					"otherwise take effect and enable S3 ACLs); an imported bucket keeps its value. Changing it restarts " +
					"the S3 service.",
				Validators: []validator.String{stringvalidator.OneOf(objectOwnerships...)},
			},
			"versioning": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "OFF (default), ENABLED or SUSPENDED. Licensed feature. One-way: once ENABLED or SUSPENDED a bucket " +
					"only moves between those two; a plan back to OFF is refused unless force_disable_versioning = true, " +
					"which destroys every stored object version.",
				Validators:    []validator.String{stringvalidator.OneOf(versionings...)},
				PlanModifiers: []planmodifier.String{planmod.ResetWhenUnsetString(versioningOff)},
			},
			"force_disable_versioning": schema.BoolAttribute{
				Optional: true,
				Description: "Set to true to allow versioning to go from ENABLED or SUSPENDED back to OFF. TrueNAS then runs " +
					"sharing.s3.force_disable_versioning, which deletes every prior version of every object and every " +
					"delete marker, irreversibly (ZFS snapshots of the dataset still hold them until destroyed), and " +
					"clears snapshot_versions. Refused while object_lock is enabled. Provider-only; never sent to TrueNAS.",
			},
			"object_lock": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				Description: "Whether S3 object lock is enabled. Licensed feature. Requires versioning = \"ENABLED\" and a " +
					"permissions_model other than MULTIPROTOCOL. One-way: it is latched on the dataset and cannot be " +
					"disabled; a plan from true to false is refused.",
				PlanModifiers: []planmodifier.Bool{planmod.ResetWhenUnsetBool(false)},
			},
			"object_lock_default_mode": schema.StringAttribute{
				Optional:    true,
				Description: "Retention mode of the default object lock rule, GOVERNANCE or COMPLIANCE; unset for no default rule.",
				Validators: []validator.String{
					stringvalidator.OneOf(objectLockModes...),
					stringvalidator.AlsoRequires(path.MatchRoot("object_lock_default_days")),
				},
			},
			"object_lock_default_days": schema.Int64Attribute{
				Optional:    true,
				Description: "Retention period of the default object lock rule in days, 1 to 36500.",
				Validators: []validator.Int64{
					int64validator.Between(1, 36500),
					int64validator.AlsoRequires(path.MatchRoot("object_lock_default_mode")),
				},
			},
			"snapshot_versions": schema.ListAttribute{
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				Description: "Patterns over the names of the bucket dataset's ZFS snapshots (* and ? the only metacharacters, " +
					"each matched against a whole name). Every selected snapshot serves each object's state frozen in it " +
					"as a read-only version, listed by ListObjectVersions and readable by version id. Needs versioning " +
					"ENABLED or SUSPENDED. Default none; removing it from the configuration clears the selection.",
				PlanModifiers: []planmodifier.List{planmod.ResetWhenUnsetList(types.ListValueMust(types.StringType, []attr.Value{}))},
			},
			"snapshot_versions_max": schema.Int64Attribute{
				Optional: true,
				Computed: true,
				Description: "How many of the newest selected snapshots one ListObjectVersions listing consults (default 64). " +
					"Bounds the listing only: a selected snapshot beyond it still serves by its version id.",
				Validators:    []validator.Int64{int64validator.AtLeast(1)},
				PlanModifiers: []planmodifier.Int64{planmod.ResetWhenUnsetInt64(64)},
			},
			"multipart_etag": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "ETag format for objects created by multipart upload. MINTED (default): an opaque token. " +
					"COMPOSITE: the standard S3 multipart ETag built from the MD5 of each part, for clients that verify " +
					"or resume uploads by computing it. Changing it restarts the S3 service.",
				Validators:    []validator.String{stringvalidator.OneOf(multipartETags...)},
				PlanModifiers: []planmodifier.String{planmod.ResetWhenUnsetString("MINTED")},
			},
			"audit": schema.ListAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "S3 actions audited on this bucket, e.g. [\"PutObject\", \"DeleteObject\"]; [\"ALL\"] audits everything " +
					"(the API's \"ALL\"), an empty list audits nothing. Unset inherits the service's default_audit " +
					"(truenas_s3_config). CreateBucket and ListAllMyBuckets never match here (the service default governs " +
					"them); DeleteBucket matches this bucket's own deletion. Licensed feature: TrueNAS refuses the attribute " +
					"on an unlicensed system, so leave it unset there.",
				Validators: []validator.List{listvalidator.ValueStringsAre(stringvalidator.OneOf(auditActions...))},
			},
			"audit_overflow": schema.StringAttribute{
				Optional: true,
				Description: "What an audited request gets when no audit record slot is free: DROP sheds the record, BACKPRESSURE " +
					"delays the request. Unset inherits the service default. Licensed feature (see audit).",
				Validators: []validator.String{stringvalidator.OneOf(auditOverflows...)},
			},
			"locked": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the bucket's dataset is locked (encrypted and not unlocked).",
			},
			"tier_type": schema.StringAttribute{
				Computed: true,
				Description: "Storage tier of the bucket's dataset, REGULAR or PERFORMANCE; null when the system has no " +
					"storage tiering license. Set on the dataset, not here.",
			},
			"recover_existing": schema.BoolAttribute{
				Optional: true,
				Description: "Set to true to register a BUCKET-layout dataset that already holds a bucket (one a destroyed " +
					"truenas_s3_bucket left behind, or a bucket deregistered on TrueNAS) instead of creating a new dataset: " +
					"the bucket is restored through sharing.s3.recover from the configuration backup the dataset holds, " +
					"with this resource's name and owner, and the remaining attributes are then applied. Requires dataset. " +
					"Only read at create; provider-only, never sent to TrueNAS.",
			},
		},
	}
}
