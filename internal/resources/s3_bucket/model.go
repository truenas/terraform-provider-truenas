// Copyright TrueNAS 2026
// SPDX-License-Identifier: MPL-2.0

// Package s3_bucket manages TrueNAS S3 buckets (sharing.s3.*), available from
// TrueNAS 27.0. Each bucket is a ZFS dataset; deleting the bucket through the
// API deregisters it but leaves the dataset and its objects in place.
package s3_bucket

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// GrantModel is one bucket grant.
type GrantModel struct {
	PrincipalType types.String `tfsdk:"principal_type"`
	XID           types.Int64  `tfsdk:"xid"`
	Access        types.String `tfsdk:"access"`
}

var grantAttrTypes = map[string]attr.Type{
	"principal_type": types.StringType,
	"xid":            types.Int64Type,
	"access":         types.StringType,
}

// S3BucketModel is the Terraform state model for truenas_s3_bucket and its
// data source (the data source has the same read-only shape).
type S3BucketModel struct {
	ID                    types.Int64  `tfsdk:"id"`
	Name                  types.String `tfsdk:"name"`
	Dataset               types.String `tfsdk:"dataset"`
	Layout                types.String `tfsdk:"layout"`
	Enabled               types.Bool   `tfsdk:"enabled"`
	Owner                 types.String `tfsdk:"owner"`
	OwnerUID              types.Int64  `tfsdk:"owner_uid"`
	Grants                types.List   `tfsdk:"grants"` // List[GrantModel]
	PermissionsModel      types.String `tfsdk:"permissions_model"`
	ObjectOwnership       types.String `tfsdk:"object_ownership"`
	Versioning            types.String `tfsdk:"versioning"`
	SnapshotVersions      types.List   `tfsdk:"snapshot_versions"` // List[String]
	SnapshotVersionsMax   types.Int64  `tfsdk:"snapshot_versions_max"`
	MultipartETag         types.String `tfsdk:"multipart_etag"`
	ObjectLock            types.Bool   `tfsdk:"object_lock"`
	ObjectLockDefaultMode types.String `tfsdk:"object_lock_default_mode"`
	ObjectLockDefaultDays types.Int64  `tfsdk:"object_lock_default_days"`
	Audit                 types.List   `tfsdk:"audit"` // null inherits, [] audits nothing, ["ALL"] everything
	AuditOverflow         types.String `tfsdk:"audit_overflow"`
	Locked                types.Bool   `tfsdk:"locked"`
}

type grantAPI struct {
	PrincipalType string `json:"principal_type"`
	XID           *int64 `json:"xid"`
	Access        string `json:"access"`
}

// bucketAPI mirrors a sharing.s3 query/get_instance row.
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
	SnapshotVersions      []string        `json:"snapshot_versions"`
	SnapshotVersionsMax   int64           `json:"snapshot_versions_max"`
	MultipartETag         string          `json:"multipart_etag"`
	ObjectLock            bool            `json:"object_lock"`
	ObjectLockDefaultMode *string         `json:"object_lock_default_mode"`
	ObjectLockDefaultDays *int64          `json:"object_lock_default_days"`
	Audit                 json.RawMessage `json:"audit"` // null, [] or "ALL"/[actions]
	AuditOverflow         *string         `json:"audit_overflow"`
	Locked                bool            `json:"locked"`
}

// decodeAudit maps the API's audit value to a list; isNull distinguishes the
// "inherit the service default" null from an empty list ("audit nothing").
func decodeAudit(raw json.RawMessage) (list []string, isNull bool, err error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, true, nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return []string{s}, false, nil
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, false, fmt.Errorf("audit %s: %w", string(raw), err)
	}
	if list == nil {
		list = []string{}
	}
	return list, false, nil
}

// encodeAudit maps a model list to the API value: null -> null (inherit),
// ["ALL"] -> "ALL", anything else -> the list.
func encodeAudit(ctx context.Context, v types.List) (any, diag.Diagnostics) {
	if v.IsNull() || v.IsUnknown() {
		return nil, nil
	}
	var list []string
	diags := v.ElementsAs(ctx, &list, false)
	if len(list) == 1 && strings.EqualFold(list[0], "ALL") {
		return "ALL", diags
	}
	if list == nil {
		list = []string{}
	}
	return list, diags
}

func responseToModel(ctx context.Context, api *bucketAPI, m *S3BucketModel) diag.Diagnostics {
	var diags diag.Diagnostics
	m.ID = types.Int64Value(api.ID)
	m.Name = types.StringValue(api.Name)
	m.Dataset = types.StringValue(api.Dataset)
	m.Layout = types.StringValue(api.Layout)
	m.Enabled = types.BoolValue(api.Enabled)
	m.Owner = types.StringValue(api.Owner)
	m.OwnerUID = types.Int64Value(api.OwnerUID)
	m.PermissionsModel = types.StringValue(api.PermissionsModel)
	m.ObjectOwnership = types.StringValue(api.ObjectOwnership)
	m.Versioning = types.StringValue(api.Versioning)
	m.SnapshotVersionsMax = types.Int64Value(api.SnapshotVersionsMax)
	m.MultipartETag = types.StringValue(api.MultipartETag)
	m.ObjectLock = types.BoolValue(api.ObjectLock)
	m.Locked = types.BoolValue(api.Locked)

	grants := make([]GrantModel, 0, len(api.Grants))
	for _, g := range api.Grants {
		gm := GrantModel{PrincipalType: types.StringValue(g.PrincipalType), Access: types.StringValue(g.Access), XID: types.Int64Null()}
		if g.XID != nil {
			gm.XID = types.Int64Value(*g.XID)
		}
		grants = append(grants, gm)
	}
	gv, d := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: grantAttrTypes}, grants)
	diags.Append(d...)
	m.Grants = gv

	versions := api.SnapshotVersions
	if versions == nil {
		versions = []string{}
	}
	sv, d := types.ListValueFrom(ctx, types.StringType, versions)
	diags.Append(d...)
	m.SnapshotVersions = sv

	m.ObjectLockDefaultMode = types.StringNull()
	if api.ObjectLockDefaultMode != nil {
		m.ObjectLockDefaultMode = types.StringValue(*api.ObjectLockDefaultMode)
	}
	m.ObjectLockDefaultDays = types.Int64Null()
	if api.ObjectLockDefaultDays != nil {
		m.ObjectLockDefaultDays = types.Int64Value(*api.ObjectLockDefaultDays)
	}
	m.AuditOverflow = types.StringNull()
	if api.AuditOverflow != nil {
		m.AuditOverflow = types.StringValue(*api.AuditOverflow)
	}

	audit, auditNull, err := decodeAudit(api.Audit)
	if err != nil {
		diags.AddError("Parse sharing.s3 audit", err.Error())
		return diags
	}
	if auditNull {
		m.Audit = types.ListNull(types.StringType)
	} else {
		av, d := types.ListValueFrom(ctx, types.StringType, audit)
		diags.Append(d...)
		m.Audit = av
	}
	return diags
}

func knownString(p map[string]any, key string, v types.String) {
	if !v.IsNull() && !v.IsUnknown() {
		p[key] = v.ValueString()
	}
}

func knownBool(p map[string]any, key string, v types.Bool) {
	if !v.IsNull() && !v.IsUnknown() {
		p[key] = v.ValueBool()
	}
}

func knownInt64(p map[string]any, key string, v types.Int64) {
	if !v.IsNull() && !v.IsUnknown() {
		p[key] = v.ValueInt64()
	}
}

func nullableString(p map[string]any, key string, v types.String) {
	if v.IsUnknown() {
		return
	}
	if v.IsNull() {
		p[key] = nil
		return
	}
	p[key] = v.ValueString()
}

func nullableInt64(p map[string]any, key string, v types.Int64) {
	if v.IsUnknown() {
		return
	}
	if v.IsNull() {
		p[key] = nil
		return
	}
	p[key] = v.ValueInt64()
}

func listStrings(ctx context.Context, v types.List) ([]string, diag.Diagnostics) {
	var list []string
	diags := v.ElementsAs(ctx, &list, false)
	if list == nil {
		list = []string{}
	}
	return list, diags
}

// bucketPayload builds the create/update argument. create adds the two
// create-only fields; update leaves them out because sharing.s3.update
// refuses dataset/layout changes.
func (m *S3BucketModel) bucketPayload(ctx context.Context, create bool) (map[string]any, diag.Diagnostics) {
	var diags diag.Diagnostics
	p := map[string]any{"name": m.Name.ValueString(), "owner": m.Owner.ValueString()}
	if create {
		if !m.Dataset.IsNull() && !m.Dataset.IsUnknown() && m.Dataset.ValueString() != "" {
			p["dataset"] = m.Dataset.ValueString()
		}
		knownString(p, "layout", m.Layout)
	}
	knownBool(p, "enabled", m.Enabled)
	knownString(p, "permissions_model", m.PermissionsModel)
	knownString(p, "object_ownership", m.ObjectOwnership)
	knownString(p, "versioning", m.Versioning)
	knownInt64(p, "snapshot_versions_max", m.SnapshotVersionsMax)
	knownString(p, "multipart_etag", m.MultipartETag)
	knownBool(p, "object_lock", m.ObjectLock)

	if !m.Grants.IsNull() && !m.Grants.IsUnknown() {
		var items []GrantModel
		diags.Append(m.Grants.ElementsAs(ctx, &items, false)...)
		out := make([]map[string]any, 0, len(items))
		for _, g := range items {
			e := map[string]any{"principal_type": g.PrincipalType.ValueString(), "access": g.Access.ValueString()}
			if !g.XID.IsNull() && !g.XID.IsUnknown() {
				e["xid"] = g.XID.ValueInt64()
			}
			out = append(out, e)
		}
		p["grants"] = out
	}
	if !m.SnapshotVersions.IsNull() && !m.SnapshotVersions.IsUnknown() {
		list, d := listStrings(ctx, m.SnapshotVersions)
		diags.Append(d...)
		p["snapshot_versions"] = list
	}
	if !m.Audit.IsUnknown() {
		v, d := encodeAudit(ctx, m.Audit)
		diags.Append(d...)
		p["audit"] = v
	}
	nullableString(p, "audit_overflow", m.AuditOverflow)
	nullableString(p, "object_lock_default_mode", m.ObjectLockDefaultMode)
	nullableInt64(p, "object_lock_default_days", m.ObjectLockDefaultDays)
	return p, diags
}

func (m *S3BucketModel) createPayload(ctx context.Context) (map[string]any, diag.Diagnostics) {
	return m.bucketPayload(ctx, true)
}

func (m *S3BucketModel) updatePayload(ctx context.Context) (map[string]any, diag.Diagnostics) {
	return m.bucketPayload(ctx, false)
}

func versioningRegression(state, plan string) bool {
	return state != "" && state != "OFF" && plan == "OFF"
}

func objectLockRegression(state, plan bool) bool {
	return state && !plan
}

// versioningOneWay rejects returning a bucket's versioning to OFF: TrueNAS
// makes that one-way, and only sharing.s3.force_disable_versioning (which
// destroys every stored version) can do it.
type versioningOneWay struct{}

func (versioningOneWay) Description(context.Context) string {
	return "Rejects returning versioning to OFF."
}

func (m versioningOneWay) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (versioningOneWay) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.State.Raw.IsNull() || req.StateValue.IsNull() || req.StateValue.IsUnknown() {
		return
	}
	if req.PlanValue.IsNull() || req.PlanValue.IsUnknown() {
		return
	}
	if versioningRegression(req.StateValue.ValueString(), req.PlanValue.ValueString()) {
		resp.Diagnostics.AddAttributeError(req.Path, "versioning cannot return to OFF",
			"TrueNAS cannot turn bucket versioning back to OFF: it is a one-way setting. Destroying every stored version requires sharing.s3.force_disable_versioning outside Terraform.")
	}
}

// objectLockOneWay rejects disabling object lock, which TrueNAS also makes
// one-way.
type objectLockOneWay struct{}

func (objectLockOneWay) Description(context.Context) string {
	return "Rejects disabling object lock once enabled."
}

func (m objectLockOneWay) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (objectLockOneWay) PlanModifyBool(_ context.Context, req planmodifier.BoolRequest, resp *planmodifier.BoolResponse) {
	if req.State.Raw.IsNull() || req.StateValue.IsNull() || req.StateValue.IsUnknown() {
		return
	}
	if req.PlanValue.IsNull() || req.PlanValue.IsUnknown() {
		return
	}
	if objectLockRegression(req.StateValue.ValueBool(), req.PlanValue.ValueBool()) {
		resp.Diagnostics.AddAttributeError(req.Path, "object lock cannot be disabled",
			"TrueNAS latches object lock on the bucket's dataset: it cannot be turned off once enabled.")
	}
}
