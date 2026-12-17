// Copyright TrueNAS 2026
// SPDX-License-Identifier: MPL-2.0

package s3_bucket

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// row27 is a sharing.s3.get_instance row as TrueNAS 27.0 returns it (grant
// access as a level, audit null, no tier).
const row27 = `{"id": 4, "name": "media", "dataset": "tank/s3/media", "layout": "BUCKET", "enabled": true,
 "owner": "svc", "owner_uid": 3003,
 "grants": [{"principal_type": "EVERYONE", "xid": null, "access": "READONLY", "name": ""},
            {"principal_type": "USER", "xid": 3003, "access": "DENY", "name": "svc"}],
 "permissions_model": "S3", "object_ownership": "BUCKET_OWNER_ENFORCED", "versioning": "OFF",
 "snapshot_versions": [], "snapshot_versions_max": 64, "multipart_etag": "MINTED", "object_lock": false,
 "object_lock_default_mode": null, "object_lock_default_days": null, "audit": null, "audit_overflow": null,
 "locked": false, "tier": null}`

// row28 adds what 28.0 returns: a grant with an action list, audit "ALL",
// a tier, object lock defaults.
const row28 = `{"id": 21, "name": "state", "dataset": "fast/s3/state", "layout": "BUCKET", "enabled": false,
 "owner": "svc", "owner_uid": 3009,
 "grants": [{"principal_type": "GROUP", "xid": 3010, "access": ["GetObject", "ListBucket"], "name": "ops"}],
 "permissions_model": "MULTIPROTOCOL", "object_ownership": "OBJECT_WRITER", "versioning": "ENABLED",
 "snapshot_versions": ["auto-*"], "snapshot_versions_max": 10, "multipart_etag": "COMPOSITE", "object_lock": true,
 "object_lock_default_mode": "GOVERNANCE", "object_lock_default_days": 30, "audit": "ALL", "audit_overflow": "DROP",
 "locked": null, "tier": {"tier_type": "PERFORMANCE", "tier_job": null}}`

func parseRow(t *testing.T, s string) *bucketAPI {
	t.Helper()
	var api bucketAPI
	if err := json.Unmarshal([]byte(s), &api); err != nil {
		t.Fatalf("parse row: %v", err)
	}
	return &api
}

func strList(t *testing.T, l types.List) []string {
	t.Helper()
	if l.IsNull() {
		return nil
	}
	var out []string
	if d := l.ElementsAs(context.Background(), &out, false); d.HasError() {
		t.Fatalf("list: %v", d)
	}
	return out
}

func TestFromAPI_27(t *testing.T) {
	var m S3BucketModel
	if d := m.fromAPI(context.Background(), parseRow(t, row27)); d.HasError() {
		t.Fatalf("fromAPI: %v", d)
	}
	if m.ID.ValueInt64() != 4 || m.Name.ValueString() != "media" || m.Dataset.ValueString() != "tank/s3/media" {
		t.Errorf("identity fields: %v %v %v", m.ID, m.Name, m.Dataset)
	}
	if !m.Audit.IsNull() || !m.AuditOverflow.IsNull() {
		t.Errorf("null audit must stay null (inherit): %v %v", m.Audit, m.AuditOverflow)
	}
	if !m.TierType.IsNull() || m.Locked.ValueBool() {
		t.Errorf("tier null -> tier_type null, locked false: %v %v", m.TierType, m.Locked)
	}
	if !m.ObjectLockDefaultMode.IsNull() || !m.ObjectLockDefaultDays.IsNull() {
		t.Errorf("object lock defaults must be null: %v %v", m.ObjectLockDefaultMode, m.ObjectLockDefaultDays)
	}
	if got := strList(t, m.SnapshotVersions); got == nil || len(got) != 0 {
		t.Errorf("snapshot_versions: want empty list, got %v (null=%v)", got, m.SnapshotVersions.IsNull())
	}
	var grants []GrantModel
	if d := m.Grants.ElementsAs(context.Background(), &grants, false); d.HasError() {
		t.Fatalf("grants: %v", d)
	}
	if len(grants) != 2 {
		t.Fatalf("grants: want 2, got %d", len(grants))
	}
	if grants[0].PrincipalType.ValueString() != "EVERYONE" || !grants[0].XID.IsNull() || grants[0].Access.ValueString() != "READONLY" || !grants[0].Actions.IsNull() || grants[0].Name.ValueString() != "" {
		t.Errorf("grant 0: %+v", grants[0])
	}
	if grants[1].XID.ValueInt64() != 3003 || grants[1].Access.ValueString() != "DENY" || grants[1].Name.ValueString() != "svc" {
		t.Errorf("grant 1: %+v", grants[1])
	}
	if !m.ForceDisableVersioning.IsNull() || !m.RecoverExisting.IsNull() {
		t.Errorf("provider-only flags must be null after a read from zero: %v %v", m.ForceDisableVersioning, m.RecoverExisting)
	}
}

func TestFromAPI_28(t *testing.T) {
	var m S3BucketModel
	if d := m.fromAPI(context.Background(), parseRow(t, row28)); d.HasError() {
		t.Fatalf("fromAPI: %v", d)
	}
	if got := strList(t, m.Audit); !reflect.DeepEqual(got, []string{AuditAll}) {
		t.Errorf("audit \"ALL\" -> [\"ALL\"], got %v", got)
	}
	if m.AuditOverflow.ValueString() != "DROP" || m.TierType.ValueString() != "PERFORMANCE" || !m.Locked.IsNull() {
		t.Errorf("audit_overflow/tier_type/locked: %v %v %v", m.AuditOverflow, m.TierType, m.Locked)
	}
	if m.ObjectLockDefaultMode.ValueString() != "GOVERNANCE" || m.ObjectLockDefaultDays.ValueInt64() != 30 {
		t.Errorf("object lock defaults: %v %v", m.ObjectLockDefaultMode, m.ObjectLockDefaultDays)
	}
	var grants []GrantModel
	if d := m.Grants.ElementsAs(context.Background(), &grants, false); d.HasError() {
		t.Fatalf("grants: %v", d)
	}
	if len(grants) != 1 || !grants[0].Access.IsNull() || !reflect.DeepEqual(strList(t, grants[0].Actions), []string{"GetObject", "ListBucket"}) {
		t.Errorf("action-list grant: %+v", grants)
	}
}

func TestDataSourceModel_fromAPI(t *testing.T) {
	var m S3BucketDataSourceModel
	if d := m.fromAPI(context.Background(), parseRow(t, row28)); d.HasError() {
		t.Fatalf("fromAPI: %v", d)
	}
	if m.Name.ValueString() != "state" || m.Versioning.ValueString() != "ENABLED" || m.OwnerUID.ValueInt64() != 3009 {
		t.Errorf("data source fields: %v %v %v", m.Name, m.Versioning, m.OwnerUID)
	}
}

func TestCreatePayload(t *testing.T) {
	ctx := context.Background()
	grants, d := types.ListValueFrom(ctx, grantObjectType, []GrantModel{
		{PrincipalType: types.StringValue("EVERYONE"), XID: types.Int64Null(), Access: types.StringValue("READONLY"), Actions: types.ListNull(types.StringType), Name: types.StringUnknown()},
		{PrincipalType: types.StringValue("GROUP"), XID: types.Int64Value(3010), Access: types.StringNull(),
			Actions: types.ListValueMust(types.StringType, []attr.Value{types.StringValue("GetObject")}), Name: types.StringUnknown()},
	})
	if d.HasError() {
		t.Fatal(d)
	}
	m := S3BucketModel{
		Name: types.StringValue("media"), Dataset: types.StringValue("tank/s3/media"), Layout: types.StringValue("BUCKET"),
		Owner: types.StringValue("svc"), Enabled: types.BoolValue(true), Grants: grants,
		PermissionsModel: types.StringValue("S3"), ObjectOwnership: types.StringValue("BUCKET_OWNER_ENFORCED"),
		Versioning: types.StringValue("OFF"), ObjectLock: types.BoolValue(false),
		ObjectLockDefaultMode: types.StringNull(), ObjectLockDefaultDays: types.Int64Null(),
		SnapshotVersions: types.ListValueMust(types.StringType, []attr.Value{}), SnapshotVersionsMax: types.Int64Value(64),
		MultipartETag: types.StringValue("MINTED"), Audit: types.ListNull(types.StringType), AuditOverflow: types.StringNull(),
	}
	p, d := m.createPayload(ctx)
	if d.HasError() {
		t.Fatal(d)
	}
	for _, k := range []string{"audit", "audit_overflow"} {
		if _, ok := p[k]; ok {
			t.Errorf("%s must be left out when null (licensed feature, refused on an unlicensed box even empty)", k)
		}
	}
	if p["layout"] != "BUCKET" || p["dataset"] != "tank/s3/media" || p["object_lock_default_mode"] != nil {
		t.Errorf("payload: %v", p)
	}
	g := p["grants"].([]map[string]any)
	if len(g) != 2 || g[0]["access"] != "READONLY" || g[0]["xid"] != nil || !reflect.DeepEqual(g[1]["access"], []string{"GetObject"}) || g[1]["xid"] != int64(3010) {
		t.Errorf("grants payload: %v", g)
	}
	for _, g := range g {
		if _, ok := g["name"]; ok {
			t.Errorf("read-only grant name must not be sent: %v", g)
		}
	}

	// An unset dataset is left out: the server creates one under
	// managed_root_dataset.
	m.Dataset = types.StringUnknown()
	p, _ = m.createPayload(ctx)
	if _, ok := p["dataset"]; ok {
		t.Errorf("unknown dataset must be left out, got %v", p["dataset"])
	}
	// ["ALL"] travels as the string "ALL".
	m.Audit = types.ListValueMust(types.StringType, []attr.Value{types.StringValue("ALL")})
	p, _ = m.createPayload(ctx)
	if p["audit"] != "ALL" {
		t.Errorf("audit [\"ALL\"] -> \"ALL\", got %v", p["audit"])
	}
}

func TestUpdatePayload_OnlyChanges(t *testing.T) {
	ctx := context.Background()
	var prior S3BucketModel
	if d := prior.fromAPI(ctx, parseRow(t, row27)); d.HasError() {
		t.Fatal(d)
	}
	plan := prior
	plan.Name = types.StringValue("media-2")
	plan.Enabled = types.BoolValue(false)
	p, d := plan.updatePayload(ctx, &prior, false)
	if d.HasError() {
		t.Fatal(d)
	}
	want := map[string]any{"name": "media-2", "enabled": false}
	if !reflect.DeepEqual(p, want) {
		t.Errorf("update payload: want %v, got %v", want, p)
	}

	// Leaving MULTIPROTOCOL: object_ownership travels even when its value
	// equals the stored fold (the server demands it in the same call).
	var mp S3BucketModel
	if d := mp.fromAPI(ctx, parseRow(t, row28)); d.HasError() {
		t.Fatal(d)
	}
	plan = mp
	plan.PermissionsModel = types.StringValue("S3")
	p, _ = plan.updatePayload(ctx, &mp, false)
	if p["permissions_model"] != "S3" || p["object_ownership"] != "OBJECT_WRITER" {
		t.Errorf("permissions_model change must carry object_ownership: %v", p)
	}
	// Removing audit / audit_overflow returns the bucket to the service
	// default: the update carries explicit nulls.
	plan = mp
	plan.Audit = types.ListNull(types.StringType)
	plan.AuditOverflow = types.StringNull()
	p, _ = plan.updatePayload(ctx, &mp, false)
	if v, ok := p["audit"]; !ok || v != nil {
		t.Errorf("removed audit must be sent as null, got %v (present=%v)", v, ok)
	}
	if v, ok := p["audit_overflow"]; !ok || v != nil {
		t.Errorf("removed audit_overflow must be sent as null, got %v (present=%v)", v, ok)
	}
	// ...and an audit that was never set is not sent at all.
	var plain S3BucketModel
	if d := plain.fromAPI(ctx, parseRow(t, row27)); d.HasError() {
		t.Fatal(d)
	}
	plan = plain
	plan.Name = types.StringValue("x-media")
	p, _ = plan.updatePayload(ctx, &plain, false)
	if _, ok := p["audit"]; ok {
		t.Errorf("audit never set must stay absent: %v", p)
	}

	// Versioning off through the force path is not resent on update.
	plan = mp
	plan.Versioning = types.StringValue("OFF")
	p, _ = plan.updatePayload(ctx, &mp, true)
	if _, ok := p["versioning"]; ok {
		t.Errorf("versioning must be left out when force_disable_versioning handles it: %v", p)
	}
	if len(p) != 0 {
		t.Errorf("nothing else changed, got %v", p)
	}
}

func TestDefaults(t *testing.T) {
	if defaultPermissionsModel("BUCKET") != "S3" || defaultPermissionsModel("DATASET") != "MULTIPROTOCOL" {
		t.Error("permissions_model default follows the layout")
	}
	if defaultObjectOwnership("S3") != "BUCKET_OWNER_ENFORCED" || defaultObjectOwnership("MULTIPROTOCOL") != "OBJECT_WRITER" {
		t.Error("object_ownership default follows the permissions model")
	}
	if versioningOn("OFF") || !versioningOn("ENABLED") || !versioningOn("SUSPENDED") {
		t.Error("versioningOn")
	}
}

func TestDecodeAudit(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want []string
	}{
		{"null", nil}, {`"ALL"`, []string{"ALL"}}, {`[]`, []string{}}, {`["PutObject"]`, []string{"PutObject"}},
	} {
		got, err := decodeAudit(json.RawMessage(tc.raw))
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("decodeAudit(%s) = %v, %v; want %v", tc.raw, got, err, tc.want)
		}
	}
	if _, err := decodeAudit(json.RawMessage(`42`)); err == nil {
		t.Error("decodeAudit(42) must fail")
	}
}
