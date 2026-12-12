// Copyright TrueNAS 2026
// SPDX-License-Identifier: MPL-2.0

package s3_bucket

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/truenas/terraform-provider-truenas/internal/client"
)

var _ datasource.DataSource = &S3BucketDataSource{}

// S3BucketDataSource implements the truenas_s3_bucket data source (lookup by
// name).
type S3BucketDataSource struct{ client *client.Client }

// NewDataSource returns a new S3BucketDataSource.
func NewDataSource() datasource.DataSource { return &S3BucketDataSource{} }

func (d *S3BucketDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_s3_bucket"
}

func (d *S3BucketDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		Description: "Looks up a TrueNAS S3 bucket by name (sharing.s3.query; TrueNAS 27.0 and later).",
		Attributes: map[string]dschema.Attribute{
			"id":        dschema.Int64Attribute{Computed: true, Description: "Numeric identifier of the bucket."},
			"name":      dschema.StringAttribute{Required: true, Description: "Bucket name to look up."},
			"dataset":   dschema.StringAttribute{Computed: true, Description: "ZFS dataset holding the bucket."},
			"layout":    dschema.StringAttribute{Computed: true, Description: "BUCKET or DATASET."},
			"enabled":   dschema.BoolAttribute{Computed: true, Description: "Whether the bucket is served."},
			"owner":     dschema.StringAttribute{Computed: true, Description: "Account that owns the bucket."},
			"owner_uid": dschema.Int64Attribute{Computed: true, Description: "uid of the owning account."},
			"grants": dschema.ListNestedAttribute{
				Computed:    true,
				Description: "Who may access the bucket beyond its owner.",
				NestedObject: dschema.NestedAttributeObject{Attributes: map[string]dschema.Attribute{
					"principal_type": dschema.StringAttribute{Computed: true, Description: "USER, GROUP or EVERYONE."},
					"xid":            dschema.Int64Attribute{Computed: true, Description: "uid or gid; null for EVERYONE."},
					"access":         dschema.StringAttribute{Computed: true, Description: "READONLY, WRITEONLY, READWRITE or DENY."},
				}},
			},
			"permissions_model":        dschema.StringAttribute{Computed: true, Description: "S3 or MULTIPROTOCOL."},
			"object_ownership":         dschema.StringAttribute{Computed: true, Description: "S3 Object Ownership setting."},
			"versioning":               dschema.StringAttribute{Computed: true, Description: "OFF, ENABLED or SUSPENDED."},
			"snapshot_versions":        dschema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "ZFS snapshot patterns served as object versions."},
			"snapshot_versions_max":    dschema.Int64Attribute{Computed: true, Description: "How many selected snapshots a version listing consults."},
			"multipart_etag":           dschema.StringAttribute{Computed: true, Description: "MINTED or COMPOSITE."},
			"object_lock":              dschema.BoolAttribute{Computed: true, Description: "Whether object lock is enabled."},
			"object_lock_default_mode": dschema.StringAttribute{Computed: true, Description: "GOVERNANCE, COMPLIANCE or null."},
			"object_lock_default_days": dschema.Int64Attribute{Computed: true, Description: "Default retention period in days, or null."},
			"audit":                    dschema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "Audited actions; null inherits the service default, [] audits nothing, [\"ALL\"] everything."},
			"audit_overflow":           dschema.StringAttribute{Computed: true, Description: "DROP, BACKPRESSURE or null."},
			"locked":                   dschema.BoolAttribute{Computed: true, Description: "Whether the bucket's dataset is locked."},
		},
	}
}

func (d *S3BucketDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("expected *client.Client, got %T", req.ProviderData))
		return
	}
	d.client = c
}

func (d *S3BucketDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state S3BucketModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	name := state.Name.ValueString()
	raw, err := d.client.CallRead(ctx, "sharing.s3.query", [][]any{{"name", "=", name}})
	if err != nil {
		resp.Diagnostics.AddError("Read S3 bucket failed", errText(err))
		return
	}
	var rows []bucketAPI
	if err := json.Unmarshal(raw, &rows); err != nil {
		resp.Diagnostics.AddError("Parse response", err.Error())
		return
	}
	if len(rows) != 1 {
		resp.Diagnostics.AddError("S3 bucket not found", fmt.Sprintf("%d buckets named %q", len(rows), name))
		return
	}
	resp.Diagnostics.Append(responseToModel(ctx, &rows[0], &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
