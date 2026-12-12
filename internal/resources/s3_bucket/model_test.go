// Copyright TrueNAS 2026
// SPDX-License-Identifier: MPL-2.0

package s3_bucket

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

func stringList(t *testing.T, values ...string) types.List {
	t.Helper()
	if values == nil {
		values = []string{}
	}
	v, diags := types.ListValueFrom(context.Background(), types.StringType, values)
	if diags.HasError() {
		t.Fatalf("ListValueFrom: %v", diags)
	}
	return v
}

func TestAuditRoundTrip(t *testing.T) {
	cases := []struct {
		name    string
		raw     string
		want    []string
		wantNil bool
	}{
		{"inherit", "null", nil, true},
		{"nothing", "[]", []string{}, false},
		{"all", `"ALL"`, []string{"ALL"}, false},
		{"actions", `["PutObject","DeleteObject"]`, []string{"PutObject", "DeleteObject"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, isNil, err := decodeAudit(json.RawMessage(tc.raw))
			if err != nil {
				t.Fatalf("decodeAudit: %v", err)
			}
			if isNil != tc.wantNil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("decodeAudit(%s) = %v nil=%v, want %v nil=%v", tc.raw, got, isNil, tc.want, tc.wantNil)
			}
		})
	}
}

func TestEncodeAudit(t *testing.T) {
	cases := []struct {
		name string
		in   types.List
		want any
	}{
		{"null inherits", types.ListNull(types.StringType), nil},
		{"empty audits nothing", stringList(t), []string{}},
		{"all", stringList(t, "ALL"), "ALL"},
		{"actions", stringList(t, "PutObject"), []string{"PutObject"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, diags := encodeAudit(context.Background(), tc.in)
			if diags.HasError() {
				t.Fatalf("encodeAudit: %v", diags)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("encodeAudit() = %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestCreatePayloadOmitsUnknownAndCreateOnly(t *testing.T) {
	m := S3BucketModel{
		Name:                  types.StringValue("state"),
		Owner:                 types.StringValue("svc"),
		Dataset:               types.StringUnknown(),
		Layout:                types.StringUnknown(),
		Enabled:               types.BoolUnknown(),
		Grants:                types.ListUnknown(types.ObjectType{AttrTypes: grantAttrTypes}),
		PermissionsModel:      types.StringUnknown(),
		ObjectOwnership:       types.StringUnknown(),
		Versioning:            types.StringUnknown(),
		SnapshotVersions:      types.ListUnknown(types.StringType),
		SnapshotVersionsMax:   types.Int64Unknown(),
		MultipartETag:         types.StringUnknown(),
		ObjectLock:            types.BoolUnknown(),
		ObjectLockDefaultMode: types.StringNull(),
		ObjectLockDefaultDays: types.Int64Null(),
		Audit:                 types.ListNull(types.StringType),
		AuditOverflow:         types.StringNull(),
	}
	p, diags := m.createPayload(context.Background())
	if diags.HasError() {
		t.Fatalf("createPayload: %v", diags)
	}
	if p["name"] != "state" || p["owner"] != "svc" {
		t.Fatalf("name/owner missing: %#v", p)
	}
	for _, k := range []string{"dataset", "layout", "enabled", "grants", "permissions_model", "object_ownership", "versioning", "snapshot_versions", "snapshot_versions_max", "multipart_etag", "object_lock"} {
		if _, ok := p[k]; ok {
			t.Errorf("unknown %s must be omitted", k)
		}
	}
	if v, ok := p["audit"]; !ok || v != nil {
		t.Errorf("audit null must be sent as nil, got %#v", p["audit"])
	}
	if _, ok := p["dataset"]; ok {
		t.Error("dataset must not be sent when unknown")
	}
}

func TestCreatePayloadSendsConfiguredValues(t *testing.T) {
	m := S3BucketModel{
		Name:                  types.StringValue("state"),
		Owner:                 types.StringValue("svc"),
		Dataset:               types.StringValue("tank/state"),
		Layout:                types.StringValue("BUCKET"),
		Enabled:               types.BoolValue(true),
		Grants:                types.ListNull(types.ObjectType{AttrTypes: grantAttrTypes}),
		PermissionsModel:      types.StringValue("S3"),
		ObjectOwnership:       types.StringValue("BUCKET_OWNER_ENFORCED"),
		Versioning:            types.StringValue("OFF"),
		SnapshotVersions:      stringList(t),
		SnapshotVersionsMax:   types.Int64Value(64),
		MultipartETag:         types.StringValue("MINTED"),
		ObjectLock:            types.BoolValue(false),
		ObjectLockDefaultMode: types.StringNull(),
		ObjectLockDefaultDays: types.Int64Null(),
		Audit:                 stringList(t, "ALL"),
		AuditOverflow:         types.StringValue("DROP"),
	}
	p, diags := m.createPayload(context.Background())
	if diags.HasError() {
		t.Fatalf("createPayload: %v", diags)
	}
	for k, want := range map[string]any{
		"dataset": "tank/state", "layout": "BUCKET", "enabled": true,
		"permissions_model": "S3", "object_ownership": "BUCKET_OWNER_ENFORCED",
		"versioning": "OFF", "snapshot_versions_max": int64(64),
		"multipart_etag": "MINTED", "object_lock": false,
		"audit": "ALL", "audit_overflow": "DROP",
	} {
		if got := p[k]; !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %#v, want %#v", k, got, want)
		}
	}
	if !reflect.DeepEqual(p["snapshot_versions"], []string{}) {
		t.Errorf("snapshot_versions = %#v", p["snapshot_versions"])
	}
}

func TestUpdatePayloadExcludesCreateOnly(t *testing.T) {
	m := S3BucketModel{
		ID:                    types.Int64Value(3),
		Name:                  types.StringValue("renamed"),
		Owner:                 types.StringValue("svc"),
		Dataset:               types.StringValue("tank/state"),
		Layout:                types.StringValue("BUCKET"),
		Enabled:               types.BoolValue(false),
		Grants:                types.ListNull(types.ObjectType{AttrTypes: grantAttrTypes}),
		PermissionsModel:      types.StringValue("S3"),
		ObjectOwnership:       types.StringValue("BUCKET_OWNER_ENFORCED"),
		Versioning:            types.StringValue("OFF"),
		SnapshotVersions:      types.ListNull(types.StringType),
		SnapshotVersionsMax:   types.Int64Value(64),
		MultipartETag:         types.StringValue("MINTED"),
		ObjectLock:            types.BoolValue(false),
		ObjectLockDefaultMode: types.StringNull(),
		ObjectLockDefaultDays: types.Int64Null(),
		Audit:                 types.ListNull(types.StringType),
		AuditOverflow:         types.StringNull(),
	}
	p, diags := m.updatePayload(context.Background())
	if diags.HasError() {
		t.Fatalf("updatePayload: %v", diags)
	}
	if p["name"] != "renamed" {
		t.Errorf("rename not sent: %#v", p)
	}
	for _, k := range []string{"id", "dataset", "layout", "owner_uid", "locked"} {
		if _, ok := p[k]; ok {
			t.Errorf("%s must not be sent on update", k)
		}
	}
	for _, k := range []string{"audit", "audit_overflow", "object_lock_default_mode", "object_lock_default_days"} {
		if v, ok := p[k]; !ok || v != nil {
			t.Errorf("%s null must be sent as nil on update, got %#v (present=%v)", k, v, ok)
		}
	}
}

func TestResponseToModel(t *testing.T) {
	raw := `{"id":7,"name":"state","dataset":"tank/state","layout":"BUCKET","enabled":true,
		"owner":"svc","owner_uid":3000,"grants":[{"principal_type":"EVERYONE","xid":null,"access":"READONLY","name":""}],
		"permissions_model":"S3","object_ownership":"BUCKET_OWNER_ENFORCED","versioning":"OFF",
		"snapshot_versions":[],"snapshot_versions_max":64,"multipart_etag":"MINTED","object_lock":false,
		"object_lock_default_mode":null,"object_lock_default_days":null,"audit":null,"audit_overflow":null,
		"locked":false,"tier":null}`
	var api bucketAPI
	if err := json.Unmarshal([]byte(raw), &api); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	var m S3BucketModel
	if diags := responseToModel(context.Background(), &api, &m); diags.HasError() {
		t.Fatalf("responseToModel: %v", diags)
	}
	if m.ID.ValueInt64() != 7 || m.Name.ValueString() != "state" || m.Dataset.ValueString() != "tank/state" {
		t.Fatalf("identity/dataset wrong: %#v", m)
	}
	if !m.Audit.IsNull() {
		t.Errorf("audit must stay null (inherit), got %#v", m.Audit)
	}
	if m.Grants.IsNull() || len(m.Grants.Elements()) != 1 {
		t.Errorf("grants not mapped: %#v", m.Grants)
	}
	if m.ObjectLockDefaultMode.IsNull() != true || m.AuditOverflow.IsNull() != true {
		t.Errorf("nullables not mapped")
	}
	if m.OwnerUID.ValueInt64() != 3000 || m.Locked.ValueBool() {
		t.Errorf("computed fields wrong")
	}
}

func TestOneWayHelpers(t *testing.T) {
	if !versioningRegression("ENABLED", "OFF") || !versioningRegression("SUSPENDED", "OFF") {
		t.Error("non-OFF to OFF must be rejected")
	}
	if versioningRegression("OFF", "ENABLED") || versioningRegression("ENABLED", "SUSPENDED") {
		t.Error("forward versioning transitions must be allowed")
	}
	if !objectLockRegression(true, false) {
		t.Error("true to false must be rejected")
	}
	if objectLockRegression(false, true) {
		t.Error("false to true must be allowed")
	}
}
