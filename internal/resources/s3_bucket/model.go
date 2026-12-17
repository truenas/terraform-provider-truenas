// Copyright TrueNAS 2026
// SPDX-License-Identifier: MPL-2.0

// Package s3_bucket manages TrueNAS S3 buckets (sharing.s3.*), available from
// TrueNAS 27.0.
package s3_bucket

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Enumerations the API accepts. The audit list and the grant action list
// grew by three bucket-policy actions in 28.0; sending one of them to 27.0
// is refused by the server's own validation.
var (
	layouts           = []string{"BUCKET", "DATASET"}
	permissionsModels = []string{"S3", "MULTIPROTOCOL"}
	objectOwnerships  = []string{"BUCKET_OWNER_ENFORCED", "BUCKET_OWNER_PREFERRED", "OBJECT_WRITER"}
	versionings       = []string{"OFF", "ENABLED", "SUSPENDED"}
	multipartETags    = []string{"COMPOSITE", "MINTED"}
	objectLockModes   = []string{"GOVERNANCE", "COMPLIANCE"}
	auditOverflows    = []string{"DROP", "BACKPRESSURE"}
	principalTypes    = []string{"USER", "GROUP", "EVERYONE"}
	grantAccesses     = []string{"READONLY", "WRITEONLY", "READWRITE", "DENY"}
	// grantActions are the individual S3 actions a grant may list instead of
	// an access level (TrueNAS 28.0 and later).
	grantActions = []string{"GetObject", "PutObject", "DeleteObject", "GetObjectTagging", "PutObjectTagging",
		"DeleteObjectTagging", "ListBucket", "GetBucketLocation", "ListBucketMultipartUploads",
		"ListMultipartUploadParts", "AbortMultipartUpload", "PutObjectRetention", "PutObjectLegalHold",
		"ListAllMyBuckets", "GetObjectAcl", "PutObjectAcl", "GetBucketAcl", "PutBucketAcl", "GetBucketPolicy"}
	// auditActions are the actions a bucket's audit list may name, plus the
	// ALL sentinel (see AuditAll).
	auditActions = []string{"GetObject", "PutObject", "DeleteObject", "GetObjectTagging", "PutObjectTagging",
		"DeleteObjectTagging", "ListBucket", "GetBucketLocation", "ListBucketMultipartUploads",
		"ListMultipartUploadParts", "AbortMultipartUpload", "PutObjectRetention", "PutObjectLegalHold",
		"ListAllMyBuckets", "GetObjectAcl", "PutObjectAcl", "GetBucketAcl", "PutBucketAcl", "PutBucketVersioning",
		"CreateBucket", "DeleteBucket", "GetBucketPolicy", "PutBucketPolicy", "DeleteBucketPolicy", AuditAll}
)

// AuditAll is the audit list element that stands for the API's "ALL".
const AuditAll = "ALL"

const (
	layoutBucket         = "BUCKET"
	layoutDataset        = "DATASET"
	modelS3              = "S3"
	modelMultiprotocol   = "MULTIPROTOCOL"
	ownershipEnforced    = "BUCKET_OWNER_ENFORCED"
	ownershipObjectWrite = "OBJECT_WRITER"
	versioningOff        = "OFF"
)

// GrantModel is one bucket grant. Exactly one of access (a level) and
// actions (a list of S3 actions, TrueNAS 28.0+) is set.
type GrantModel struct {
	PrincipalType types.String `tfsdk:"principal_type"`
	XID           types.Int64  `tfsdk:"xid"`
	Access        types.String `tfsdk:"access"`
	Actions       types.List   `tfsdk:"actions"` // List[String]
	Name          types.String `tfsdk:"name"`
}

var grantAttrTypes = map[string]attr.Type{
	"principal_type": types.StringType,
	"xid":            types.Int64Type,
	"access":         types.StringType,
	"actions":        types.ListType{ElemType: types.StringType},
	"name":           types.StringType,
}

var grantObjectType = types.ObjectType{AttrTypes: grantAttrTypes}

// S3BucketModel is the Terraform state model for truenas_s3_bucket.
type S3BucketModel struct {
	ID                    types.Int64  `tfsdk:"id"`
	Name                  types.String `tfsdk:"name"`
	Dataset               types.String `tfsdk:"dataset"`
	Layout                types.String `tfsdk:"layout"`
	Owner                 types.String `tfsdk:"owner"`
	OwnerUID              types.Int64  `tfsdk:"owner_uid"`
	Enabled               types.Bool   `tfsdk:"enabled"`
	Grants                types.List   `tfsdk:"grants"` // List[GrantModel]
	PermissionsModel      types.String `tfsdk:"permissions_model"`
	ObjectOwnership       types.String `tfsdk:"object_ownership"`
	Versioning            types.String `tfsdk:"versioning"`
	ObjectLock            types.Bool   `tfsdk:"object_lock"`
	ObjectLockDefaultMode types.String `tfsdk:"object_lock_default_mode"`
	ObjectLockDefaultDays types.Int64  `tfsdk:"object_lock_default_days"`
	SnapshotVersions      types.List   `tfsdk:"snapshot_versions"` // List[String]
	SnapshotVersionsMax   types.Int64  `tfsdk:"snapshot_versions_max"`
	MultipartETag         types.String `tfsdk:"multipart_etag"`
	Audit                 types.List   `tfsdk:"audit"` // List[String]; null inherits; ["ALL"] <-> "ALL"
	AuditOverflow         types.String `tfsdk:"audit_overflow"`
	Locked                types.Bool   `tfsdk:"locked"`
	TierType              types.String `tfsdk:"tier_type"`

	// Provider-only flags, never sent to or returned by the API.
	ForceDisableVersioning types.Bool `tfsdk:"force_disable_versioning"`
	RecoverExisting        types.Bool `tfsdk:"recover_existing"`
}

// S3BucketDataSourceModel is the read-only model of the data source (looked
// up by name).
type S3BucketDataSourceModel struct {
	ID                    types.Int64  `tfsdk:"id"`
	Name                  types.String `tfsdk:"name"`
	Dataset               types.String `tfsdk:"dataset"`
	Layout                types.String `tfsdk:"layout"`
	Owner                 types.String `tfsdk:"owner"`
	OwnerUID              types.Int64  `tfsdk:"owner_uid"`
	Enabled               types.Bool   `tfsdk:"enabled"`
	Grants                types.List   `tfsdk:"grants"`
	PermissionsModel      types.String `tfsdk:"permissions_model"`
	ObjectOwnership       types.String `tfsdk:"object_ownership"`
	Versioning            types.String `tfsdk:"versioning"`
	ObjectLock            types.Bool   `tfsdk:"object_lock"`
	ObjectLockDefaultMode types.String `tfsdk:"object_lock_default_mode"`
	ObjectLockDefaultDays types.Int64  `tfsdk:"object_lock_default_days"`
	SnapshotVersions      types.List   `tfsdk:"snapshot_versions"`
	SnapshotVersionsMax   types.Int64  `tfsdk:"snapshot_versions_max"`
	MultipartETag         types.String `tfsdk:"multipart_etag"`
	Audit                 types.List   `tfsdk:"audit"`
	AuditOverflow         types.String `tfsdk:"audit_overflow"`
	Locked                types.Bool   `tfsdk:"locked"`
	TierType              types.String `tfsdk:"tier_type"`
}

// grantAPI is one grant as sharing.s3 returns it. access is a level string,
// or (28.0+) an array of actions.
type grantAPI struct {
	PrincipalType string          `json:"principal_type"`
	XID           *int64          `json:"xid"`
	Access        json.RawMessage `json:"access"`
	Name          string          `json:"name"`
}

// bucketAPI mirrors a sharing.s3 row.
type bucketAPI struct {
	ID                    int64           `json:"id"`
	Name                  string          `json:"name"`
	Dataset               string          `json:"dataset"`
	Layout                string          `json:"layout"`
	Enabled               bool            `json:"enabled"`
	Owner                 string          `json:"owner"`
	OwnerUID              int64           `json:"owner_uid"`
	Grants                []grantAPI      `json:"grants"`
	PermissionsModel      string          `json:"permissions_model"`
	ObjectOwnership       string          `json:"object_ownership"`
	Versioning            string          `json:"versioning"`
	ObjectLock            bool            `json:"object_lock"`
	ObjectLockDefaultMode *string         `json:"object_lock_default_mode"`
	ObjectLockDefaultDays *int64          `json:"object_lock_default_days"`
	SnapshotVersions      []string        `json:"snapshot_versions"`
	SnapshotVersionsMax   int64           `json:"snapshot_versions_max"`
	MultipartETag         string          `json:"multipart_etag"`
	Audit                 json.RawMessage `json:"audit"` // array, "ALL" or null
	AuditOverflow         *string         `json:"audit_overflow"`
	Locked                *bool           `json:"locked"`
	Tier                  *struct {
		TierType string `json:"tier_type"`
	} `json:"tier"`
}

// decodeAudit maps the API's audit (array, "ALL" or null) to the model list:
// null stays null (inherit the service default).
func decodeAudit(raw json.RawMessage) ([]string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return []string{s}, nil
	}
	var list []string
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("audit %s: %w", string(raw), err)
	}
	if list == nil {
		list = []string{}
	}
	return list, nil
}

// encodeAudit maps the model list to the API value: ["ALL"] becomes the
// string "ALL", anything else is sent as the list.
func encodeAudit(list []string) any {
	if len(list) == 1 && strings.EqualFold(list[0], AuditAll) {
		return AuditAll
	}
	if list == nil {
		return []string{}
	}
	return list
}

func stringPtrValue(p *string) types.String {
	if p == nil {
		return types.StringNull()
	}
	return types.StringValue(*p)
}

func int64PtrValue(p *int64) types.Int64 {
	if p == nil {
		return types.Int64Null()
	}
	return types.Int64Value(*p)
}

// grantsFromAPI converts the API grant rows to the model list.
func grantsFromAPI(ctx context.Context, rows []grantAPI) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	grants := make([]GrantModel, 0, len(rows))
	for _, g := range rows {
		gm := GrantModel{
			PrincipalType: types.StringValue(g.PrincipalType),
			XID:           int64PtrValue(g.XID),
			Access:        types.StringNull(),
			Actions:       types.ListNull(types.StringType),
			Name:          types.StringValue(g.Name),
		}
		var level string
		if err := json.Unmarshal(g.Access, &level); err == nil {
			gm.Access = types.StringValue(level)
		} else {
			var actions []string
			if err := json.Unmarshal(g.Access, &actions); err != nil {
				diags.AddError("Parse grant access", fmt.Sprintf("grant access %s is neither a level nor a list of actions: %s", string(g.Access), err))
				return types.ListNull(grantObjectType), diags
			}
			if actions == nil {
				actions = []string{}
			}
			lv, d := types.ListValueFrom(ctx, types.StringType, actions)
			diags.Append(d...)
			gm.Actions = lv
		}
		grants = append(grants, gm)
	}
	lv, d := types.ListValueFrom(ctx, grantObjectType, grants)
	diags.Append(d...)
	return lv, diags
}

// grantsPayload converts the model grants to the API list. The read-only
// name is left out.
func grantsPayload(ctx context.Context, grants types.List) ([]map[string]any, diag.Diagnostics) {
	var diags diag.Diagnostics
	if grants.IsNull() || grants.IsUnknown() {
		return []map[string]any{}, diags
	}
	var rows []GrantModel
	diags.Append(grants.ElementsAs(ctx, &rows, false)...)
	if diags.HasError() {
		return nil, diags
	}
	out := make([]map[string]any, 0, len(rows))
	for _, g := range rows {
		row := map[string]any{"principal_type": g.PrincipalType.ValueString()}
		if !g.XID.IsNull() && !g.XID.IsUnknown() {
			row["xid"] = g.XID.ValueInt64()
		}
		switch {
		case !g.Access.IsNull() && !g.Access.IsUnknown():
			row["access"] = g.Access.ValueString()
		case !g.Actions.IsNull() && !g.Actions.IsUnknown():
			var actions []string
			diags.Append(g.Actions.ElementsAs(ctx, &actions, false)...)
			if actions == nil {
				actions = []string{}
			}
			row["access"] = actions
		}
		out = append(out, row)
	}
	return out, diags
}

func (m *S3BucketModel) fromAPI(ctx context.Context, api *bucketAPI) diag.Diagnostics {
	var diags diag.Diagnostics
	m.ID = types.Int64Value(api.ID)
	m.Name = types.StringValue(api.Name)
	m.Dataset = types.StringValue(api.Dataset)
	m.Layout = types.StringValue(api.Layout)
	m.Owner = types.StringValue(api.Owner)
	m.OwnerUID = types.Int64Value(api.OwnerUID)
	m.Enabled = types.BoolValue(api.Enabled)
	gv, d := grantsFromAPI(ctx, api.Grants)
	diags.Append(d...)
	m.Grants = gv
	m.PermissionsModel = types.StringValue(api.PermissionsModel)
	m.ObjectOwnership = types.StringValue(api.ObjectOwnership)
	m.Versioning = types.StringValue(api.Versioning)
	m.ObjectLock = types.BoolValue(api.ObjectLock)
	m.ObjectLockDefaultMode = stringPtrValue(api.ObjectLockDefaultMode)
	m.ObjectLockDefaultDays = int64PtrValue(api.ObjectLockDefaultDays)
	sv := api.SnapshotVersions
	if sv == nil {
		sv = []string{}
	}
	lv, d := types.ListValueFrom(ctx, types.StringType, sv)
	diags.Append(d...)
	m.SnapshotVersions = lv
	m.SnapshotVersionsMax = types.Int64Value(api.SnapshotVersionsMax)
	m.MultipartETag = types.StringValue(api.MultipartETag)
	audit, err := decodeAudit(api.Audit)
	if err != nil {
		diags.AddError("Parse bucket audit", err.Error())
		return diags
	}
	if audit == nil {
		m.Audit = types.ListNull(types.StringType)
	} else {
		av, d := types.ListValueFrom(ctx, types.StringType, audit)
		diags.Append(d...)
		m.Audit = av
	}
	m.AuditOverflow = stringPtrValue(api.AuditOverflow)
	if api.Locked == nil {
		m.Locked = types.BoolNull()
	} else {
		m.Locked = types.BoolValue(*api.Locked)
	}
	if api.Tier == nil {
		m.TierType = types.StringNull()
	} else {
		m.TierType = types.StringValue(api.Tier.TierType)
	}
	if m.ForceDisableVersioning.IsUnknown() {
		m.ForceDisableVersioning = types.BoolNull()
	}
	if m.RecoverExisting.IsUnknown() {
		m.RecoverExisting = types.BoolNull()
	}
	return diags
}

func (m *S3BucketDataSourceModel) fromAPI(ctx context.Context, api *bucketAPI) diag.Diagnostics {
	var full S3BucketModel
	diags := full.fromAPI(ctx, api)
	if diags.HasError() {
		return diags
	}
	m.ID, m.Name, m.Dataset, m.Layout, m.Owner, m.OwnerUID, m.Enabled = full.ID, full.Name, full.Dataset, full.Layout, full.Owner, full.OwnerUID, full.Enabled
	m.Grants, m.PermissionsModel, m.ObjectOwnership, m.Versioning = full.Grants, full.PermissionsModel, full.ObjectOwnership, full.Versioning
	m.ObjectLock, m.ObjectLockDefaultMode, m.ObjectLockDefaultDays = full.ObjectLock, full.ObjectLockDefaultMode, full.ObjectLockDefaultDays
	m.SnapshotVersions, m.SnapshotVersionsMax, m.MultipartETag = full.SnapshotVersions, full.SnapshotVersionsMax, full.MultipartETag
	m.Audit, m.AuditOverflow, m.Locked, m.TierType = full.Audit, full.AuditOverflow, full.Locked, full.TierType
	return diags
}

// settingsPayload holds the fields both sharing.s3.create and
// sharing.s3.update accept, from every known attribute. A null audit /
// audit_overflow is left out (null means "inherit"; the audit feature is
// licensed and the server refuses the keys outright on an unlicensed
// system, even when empty).
func (m *S3BucketModel) settingsPayload(ctx context.Context) (map[string]any, diag.Diagnostics) {
	var diags diag.Diagnostics
	p := map[string]any{
		"name":  m.Name.ValueString(),
		"owner": m.Owner.ValueString(),
	}
	if !m.Enabled.IsNull() && !m.Enabled.IsUnknown() {
		p["enabled"] = m.Enabled.ValueBool()
	}
	if !m.Grants.IsUnknown() {
		g, d := grantsPayload(ctx, m.Grants)
		diags.Append(d...)
		p["grants"] = g
	}
	for _, f := range []struct {
		key string
		v   types.String
	}{
		{"permissions_model", m.PermissionsModel},
		{"object_ownership", m.ObjectOwnership},
		{"versioning", m.Versioning},
		{"multipart_etag", m.MultipartETag},
	} {
		if !f.v.IsNull() && !f.v.IsUnknown() {
			p[f.key] = f.v.ValueString()
		}
	}
	if !m.ObjectLock.IsNull() && !m.ObjectLock.IsUnknown() {
		p["object_lock"] = m.ObjectLock.ValueBool()
	}
	// Nullable: null clears the default rule.
	if m.ObjectLockDefaultMode.IsNull() {
		p["object_lock_default_mode"] = nil
	} else if !m.ObjectLockDefaultMode.IsUnknown() {
		p["object_lock_default_mode"] = m.ObjectLockDefaultMode.ValueString()
	}
	if m.ObjectLockDefaultDays.IsNull() {
		p["object_lock_default_days"] = nil
	} else if !m.ObjectLockDefaultDays.IsUnknown() {
		p["object_lock_default_days"] = m.ObjectLockDefaultDays.ValueInt64()
	}
	if !m.SnapshotVersions.IsUnknown() {
		var sv []string
		if !m.SnapshotVersions.IsNull() {
			diags.Append(m.SnapshotVersions.ElementsAs(ctx, &sv, false)...)
		}
		if sv == nil {
			sv = []string{}
		}
		p["snapshot_versions"] = sv
	}
	if !m.SnapshotVersionsMax.IsNull() && !m.SnapshotVersionsMax.IsUnknown() {
		p["snapshot_versions_max"] = m.SnapshotVersionsMax.ValueInt64()
	}
	if !m.Audit.IsNull() && !m.Audit.IsUnknown() {
		var audit []string
		diags.Append(m.Audit.ElementsAs(ctx, &audit, false)...)
		p["audit"] = encodeAudit(audit)
	}
	if !m.AuditOverflow.IsNull() && !m.AuditOverflow.IsUnknown() {
		p["audit_overflow"] = m.AuditOverflow.ValueString()
	}
	return p, diags
}

// createPayload builds the sharing.s3.create argument: the settings plus the
// create-only layout and dataset. An unset dataset is left out so the
// server creates one under managed_root_dataset.
func (m *S3BucketModel) createPayload(ctx context.Context) (map[string]any, diag.Diagnostics) {
	p, diags := m.settingsPayload(ctx)
	if diags.HasError() {
		return nil, diags
	}
	if !m.Layout.IsNull() && !m.Layout.IsUnknown() {
		p["layout"] = m.Layout.ValueString()
	}
	if !m.Dataset.IsNull() && !m.Dataset.IsUnknown() && m.Dataset.ValueString() != "" {
		p["dataset"] = m.Dataset.ValueString()
	}
	return p, diags
}

// updatePayload builds the sharing.s3.update argument: the settings that
// differ from prior. Unchanged values are not resent (versioning, object
// lock and audit are licensed features the server refuses on an unlicensed
// system even unchanged). object_ownership always travels with a
// permissions_model change: the server requires it when leaving
// MULTIPROTOCOL, whose stored value is the OBJECT_WRITER fold. When
// forceVersioningOff is set, versioning is handled by
// sharing.s3.force_disable_versioning and left out here.
func (m *S3BucketModel) updatePayload(ctx context.Context, prior *S3BucketModel, forceVersioningOff bool) (map[string]any, diag.Diagnostics) {
	p, diags := m.settingsPayload(ctx)
	if diags.HasError() {
		return nil, diags
	}
	pp, d := prior.settingsPayload(ctx)
	diags.Append(d...)
	if diags.HasError() {
		return nil, diags
	}
	for k, v := range p {
		if k == "object_ownership" {
			continue
		}
		if pv, ok := pp[k]; ok && reflect.DeepEqual(v, pv) {
			delete(p, k)
		}
	}
	// audit and audit_overflow are left out of settingsPayload when null, so
	// a value removed from the configuration would otherwise never reach the
	// server; send null, which means "inherit the service default" (the API
	// accepts null for both even on an unlicensed system, where only a
	// non-null value trips the licence check).
	for _, k := range []string{"audit", "audit_overflow"} {
		if _, hadPrior := pp[k]; hadPrior {
			if _, nowSet := p[k]; !nowSet {
				if _, stillSet := m.settingsKey(ctx, k); !stillSet {
					p[k] = nil
				}
			}
		}
	}
	if _, modelChanged := p["permissions_model"]; !modelChanged {
		if pv, ok := pp["object_ownership"]; ok && reflect.DeepEqual(p["object_ownership"], pv) {
			delete(p, "object_ownership")
		}
	}
	if forceVersioningOff {
		delete(p, "versioning")
	}
	return p, diags
}

// settingsKey reports whether key is present in m's settings payload.
func (m *S3BucketModel) settingsKey(ctx context.Context, key string) (any, bool) {
	p, _ := m.settingsPayload(ctx)
	v, ok := p[key]
	return v, ok
}

// defaultPermissionsModel is what the server picks when the configuration
// leaves permissions_model unset: S3 for a BUCKET layout, MULTIPROTOCOL for
// DATASET.
func defaultPermissionsModel(layout string) string {
	if layout == layoutDataset {
		return modelMultiprotocol
	}
	return modelS3
}

// defaultObjectOwnership is what the server stores when object_ownership is
// unset: BUCKET_OWNER_ENFORCED, folded to OBJECT_WRITER on a MULTIPROTOCOL
// bucket (whose ACLs stay disabled whatever is given).
func defaultObjectOwnership(permissionsModel string) string {
	if permissionsModel == modelMultiprotocol {
		return ownershipObjectWrite
	}
	return ownershipEnforced
}

// versioningOn reports whether a versioning state has history to protect.
func versioningOn(v string) bool { return v == "ENABLED" || v == "SUSPENDED" }
