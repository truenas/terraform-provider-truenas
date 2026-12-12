// Copyright TrueNAS 2026
// SPDX-License-Identifier: MPL-2.0

package s3_bucket

import (
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/truenas/terraform-provider-truenas/internal/resources/s3_config"
)

var bucketNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*[a-z0-9]$`)

func resourceSchema() schema.Schema {
	return schema.Schema{
		Description: "Manages a TrueNAS S3 bucket (sharing.s3; TrueNAS 27.0 and later). Each bucket is a ZFS dataset. " +
			"`dataset` and `layout` are create-only; the name can be renamed in place. Destroying the resource calls " +
			"sharing.s3.delete, which deregisters the bucket but leaves its dataset and objects in place — delete the " +
			"dataset separately if this resource created it and it is no longer needed. Versioning, object lock and audit " +
			"settings need a TrueNAS Connect Plus or Enterprise licence.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				Computed:      true,
				Description:   "Numeric identifier of the bucket.",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required: true,
				Description: "Bucket name: 3-63 lowercase letters, digits, dots and hyphens, starting and ending with a letter " +
					"or digit, no adjacent dots, and not an IP address. Renaming updates the bucket in place.",
				Validators: []validator.String{
					stringvalidator.LengthBetween(3, 63),
					stringvalidator.RegexMatches(bucketNamePattern, "lowercase letters, digits, dots and hyphens, starting and ending with a letter or digit"),
				},
			},
			"dataset": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "ZFS dataset holding the bucket. With `layout = \"BUCKET\"` TrueNAS creates it and it must not " +
					"exist beforehand; with `layout = \"DATASET\"` it must be an existing dataset. Omit to have TrueNAS create " +
					"one under `truenas_s3_config.managed_root_dataset` (which must then be set). Create-only.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplaceIfConfigured(),
				},
			},
			"layout": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "BUCKET (the default) is a conventional S3 bucket whose data lives in the dataset's `s3data` " +
					"directory. DATASET exposes an existing dataset read-only through S3. Create-only.",
				Validators: []validator.String{stringvalidator.OneOf("BUCKET", "DATASET")},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
			},
			"enabled": schema.BoolAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "Whether the bucket is served. Changing it reloads the S3 service. Default true.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"owner": schema.StringAttribute{
				Required:    true,
				Description: "Account that owns the bucket and bypasses its grants. Required; changing it reloads the S3 service.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"owner_uid": schema.Int64Attribute{
				Computed:      true,
				Description:   "uid of the owning account.",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"grants": schema.ListNestedAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "Who may access the bucket beyond its owner. The list replaces the whole grant list on every change.",
				PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"principal_type": schema.StringAttribute{
							Required:    true,
							Description: "USER, GROUP or EVERYONE (every account with a valid access key).",
							Validators:  []validator.String{stringvalidator.OneOf("USER", "GROUP", "EVERYONE")},
						},
						"xid": schema.Int64Attribute{
							Optional:    true,
							Description: "uid of the user or gid of the group. Required for USER and GROUP, forbidden for EVERYONE.",
						},
						"access": schema.StringAttribute{
							Required:    true,
							Description: "READONLY, WRITEONLY, READWRITE, or DENY (refuses every operation and outranks the bucket owner).",
							Validators:  []validator.String{stringvalidator.OneOf("READONLY", "WRITEONLY", "READWRITE", "DENY")},
						},
					},
				},
			},
			"permissions_model": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "S3 evaluates only the bucket's grants and object ACLs. MULTIPROTOCOL also enforces filesystem " +
					"ACLs, for datasets shared over SMB/NFS too. Default S3 (MULTIPROTOCOL for DATASET layout).",
				Validators:    []validator.String{stringvalidator.OneOf("S3", "MULTIPROTOCOL")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"object_ownership": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "S3 Object Ownership: BUCKET_OWNER_ENFORCED (default), BUCKET_OWNER_PREFERRED or OBJECT_WRITER. " +
					"A MULTIPROTOCOL bucket is always OBJECT_WRITER.",
				Validators:    []validator.String{stringvalidator.OneOf("BUCKET_OWNER_ENFORCED", "BUCKET_OWNER_PREFERRED", "OBJECT_WRITER")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"versioning": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "OFF (default), ENABLED or SUSPENDED. One-way: a bucket that left OFF cannot return to it " +
					"(sharing.s3.force_disable_versioning is the only, destructive way back). Needs a licence for ENABLED/SUSPENDED.",
				Validators:    []validator.String{stringvalidator.OneOf("OFF", "ENABLED", "SUSPENDED")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown(), versioningOneWay{}},
			},
			"snapshot_versions": schema.ListAttribute{
				Optional:      true,
				Computed:      true,
				ElementType:   types.StringType,
				Description:   "ZFS snapshot-name patterns (`*` and `?` only) served as read-only object versions. Requires versioning ENABLED or SUSPENDED.",
				PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()},
			},
			"snapshot_versions_max": schema.Int64Attribute{
				Optional:      true,
				Computed:      true,
				Description:   "How many of the newest selected snapshots a version listing consults. Default 64.",
				Validators:    []validator.Int64{int64validator.Between(1, 4294967295)},
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"multipart_etag": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "ETag for multipart objects: MINTED (default, opaque) or COMPOSITE (standard S3 multipart ETag).",
				Validators:    []validator.String{stringvalidator.OneOf("MINTED", "COMPOSITE")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"object_lock": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				Description: "Enable object lock (immutability). Requires versioning ENABLED and a permissions model other " +
					"than MULTIPROTOCOL. One-way: it cannot be disabled. Needs a licence.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown(), objectLockOneWay{}},
			},
			"object_lock_default_mode": schema.StringAttribute{
				Optional:    true,
				Description: "Retention mode of the default object-lock rule: GOVERNANCE or COMPLIANCE. Null means no default rule.",
				Validators:  []validator.String{stringvalidator.OneOf("GOVERNANCE", "COMPLIANCE")},
			},
			"object_lock_default_days": schema.Int64Attribute{
				Optional:    true,
				Description: "Retention period of the default object-lock rule in days (1-36500). Null means no default rule.",
				Validators:  []validator.Int64{int64validator.Between(1, 36500)},
			},
			"audit": schema.ListAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Actions audited on this bucket. Null inherits the service default; an empty list audits nothing; " +
					"[\"ALL\"] audits everything. Needs a licence.",
				Validators: []validator.List{listvalidator.ValueStringsAre(stringvalidator.OneOf(s3_config.AuditActions...))},
			},
			"audit_overflow": schema.StringAttribute{
				Optional:    true,
				Description: "What an audited request gets when no audit record slot is free: DROP sheds the record, BACKPRESSURE delays it. Null inherits the service default.",
				Validators:  []validator.String{stringvalidator.OneOf("DROP", "BACKPRESSURE")},
			},
			"locked": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the bucket's dataset is locked.",
			},
		},
	}
}
