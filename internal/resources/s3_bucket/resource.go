// Copyright TrueNAS 2026
// SPDX-License-Identifier: MPL-2.0

package s3_bucket

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/truenas/terraform-provider-truenas/internal/client"
	"github.com/truenas/terraform-provider-truenas/internal/listing"
	"github.com/truenas/terraform-provider-truenas/internal/planmod"
	"github.com/truenas/terraform-provider-truenas/internal/resources/s3_config"
)

// resetAttrs are the Optional+Computed attributes that return to their
// default when removed from the configuration after having been set, and
// keep the server's value otherwise (planmod.ResetWhenUnset*, plus the two
// ModifyPlan derives from the layout and the permissions model).
var resetAttrs = []string{"enabled", "grants", "versioning", "object_lock", "snapshot_versions", "snapshot_versions_max",
	"multipart_etag", "permissions_model", "object_ownership"}

var _ resource.Resource = &S3BucketResource{}
var _ resource.ResourceWithImportState = &S3BucketResource{}
var _ resource.ResourceWithIdentity = &S3BucketResource{}
var _ resource.ResourceWithModifyPlan = &S3BucketResource{}

// S3BucketResource implements truenas_s3_bucket.
type S3BucketResource struct{ client *client.Client }

// NewResource returns a new S3BucketResource.
func NewResource() resource.Resource { return &S3BucketResource{} }

func (r *S3BucketResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_s3_bucket"
}

func (r *S3BucketResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = resourceSchema()
}

func (r *S3BucketResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = listing.IntIDIdentitySchema()
}

func (r *S3BucketResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("expected *client.Client, got %T", req.ProviderData))
		return
	}
	r.client = c
}

// errText maps a missing S3 API to the clear message.
func errText(err error) string {
	if s3_config.IsUnavailable(err) {
		return s3_config.UnavailableMessage
	}
	return err.Error()
}

// ModifyPlan fills the server-dependent defaults (permissions_model follows
// the layout, object_ownership follows the permissions model) so a removed
// attribute returns to its default instead of sticking at the stored value,
// and refuses the plans the API cannot or must not carry out:
//
//   - object_ownership other than OBJECT_WRITER on a MULTIPROTOCOL bucket
//     (the server folds it to OBJECT_WRITER, which would read back as a
//     permanent diff);
//   - object_lock true -> false (latched on the dataset; no API path back);
//   - versioning ENABLED/SUSPENDED -> OFF without force_disable_versioning
//     (the only path back destroys every stored object version);
//   - recover_existing without a dataset (there is nothing to recover from).
func (r *S3BucketResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return // destroy
	}
	var plan, cfg S3BucketModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var state S3BucketModel
	creating := req.State.Raw.IsNull()
	if !creating {
		resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	// layout is create-only and read back when unset; a null config at
	// create means the server default, BUCKET.
	layout := layoutBucket
	if !plan.Layout.IsNull() && !plan.Layout.IsUnknown() {
		layout = plan.Layout.ValueString()
	}
	plan.PermissionsModel = r.derive(ctx, req, resp, "permissions_model", cfg.PermissionsModel, state.PermissionsModel,
		types.StringValue(defaultPermissionsModel(layout)), creating || !plan.Layout.IsUnknown())
	if !plan.PermissionsModel.IsUnknown() {
		pm := plan.PermissionsModel.ValueString()
		if cfg.ObjectOwnership.IsNull() {
			plan.ObjectOwnership = r.derive(ctx, req, resp, "object_ownership", cfg.ObjectOwnership, state.ObjectOwnership,
				types.StringValue(defaultObjectOwnership(pm)), true)
			// The server stores OBJECT_WRITER on a MULTIPROTOCOL bucket
			// whatever it is sent, and that fold is no choice anyone made:
			// so plan the fold while the bucket is MULTIPROTOCOL, and the
			// default (not the fold) when an unconfigured object_ownership
			// leaves MULTIPROTOCOL.
			changingModel := !creating && state.PermissionsModel.ValueString() != pm
			if pm == modelMultiprotocol || (changingModel && !planmod.IsManaged(ctx, req.Private, "object_ownership")) {
				plan.ObjectOwnership = types.StringValue(defaultObjectOwnership(pm))
				resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("object_ownership"), plan.ObjectOwnership)...)
			}
		} else if pm == modelMultiprotocol && cfg.ObjectOwnership.ValueString() != ownershipObjectWrite {
			resp.Diagnostics.AddAttributeError(path.Root("object_ownership"), "Object ownership not available on a MULTIPROTOCOL bucket",
				fmt.Sprintf("A MULTIPROTOCOL bucket is always OBJECT_WRITER with S3 ACLs disabled (the other protocols' users own the "+
					"filesystem permissions), and TrueNAS stores that value whatever is sent. Set object_ownership = \"OBJECT_WRITER\" "+
					"or leave it unset; %q needs permissions_model = \"S3\".", cfg.ObjectOwnership.ValueString()))
		}
	}
	if plan.RecoverExisting.ValueBool() && req.State.Raw.IsNull() {
		if cfg.Dataset.IsNull() {
			resp.Diagnostics.AddAttributeError(path.Root("recover_existing"), "recover_existing needs a dataset",
				"Recovery registers the bucket a dataset already holds, so dataset must name that dataset.")
		}
		if layout == layoutDataset {
			resp.Diagnostics.AddAttributeError(path.Root("recover_existing"), "recover_existing needs the BUCKET layout",
				"A DATASET-layout bucket keeps no configuration backup on its dataset, so there is nothing to recover; create it again instead.")
		}
	}
	if creating {
		return // nothing stored to protect
	}
	if state.ObjectLock.ValueBool() && !plan.ObjectLock.IsUnknown() && !plan.ObjectLock.ValueBool() {
		resp.Diagnostics.AddAttributeError(path.Root("object_lock"), "Object lock cannot be disabled",
			fmt.Sprintf("Object lock is latched on bucket %q's dataset once enabled and TrueNAS has no way back. Keep "+
				"object_lock = true; a bucket without object lock needs a new dataset.", state.Name.ValueString()))
	}
	if versioningOn(state.Versioning.ValueString()) && !plan.Versioning.IsUnknown() &&
		plan.Versioning.ValueString() == versioningOff && !plan.ForceDisableVersioning.ValueBool() {
		resp.Diagnostics.AddAttributeError(path.Root("versioning"), "Versioning cannot return to OFF",
			fmt.Sprintf("Bucket %q has versioning %s. TrueNAS only lets it move between ENABLED and SUSPENDED so stored object "+
				"versions stay reachable. The one way back to OFF is sharing.s3.force_disable_versioning, which destroys every "+
				"prior version of every object and every delete marker, irreversibly. Set versioning = \"SUSPENDED\" to stop "+
				"new versions, or set force_disable_versioning = true to accept that loss.",
				state.Name.ValueString(), state.Versioning.ValueString()))
	}
}

// derive plans an Optional+Computed attribute whose default depends on
// another attribute, with ResetWhenUnset semantics: a configured value is
// kept (and recorded as managed); a value removed from the configuration
// returns to def once; one never configured keeps the server's value; at
// create it is def when known (else left unknown for the server to fill).
func (r *S3BucketResource) derive(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse,
	name string, cfg, state, def types.String, defKnown bool) types.String {
	p := path.Root(name)
	if !cfg.IsNull() {
		resp.Diagnostics.Append(planmod.SetManaged(ctx, resp.Private, name)...)
		return cfg
	}
	var v types.String
	switch {
	case planmod.IsManaged(ctx, req.Private, name):
		resp.Diagnostics.Append(planmod.ClearManaged(ctx, resp.Private, name)...)
		v = def
	case !state.IsNull() && !state.IsUnknown():
		v = state
	case defKnown:
		v = def
	default:
		return types.StringUnknown()
	}
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, p, v)...)
	return v
}

func (r *S3BucketResource) getInstance(ctx context.Context, id int64) (*bucketAPI, error) {
	raw, err := r.client.CallRead(ctx, "sharing.s3.get_instance", id)
	if err != nil {
		return nil, err
	}
	var api bucketAPI
	if err := json.Unmarshal(raw, &api); err != nil {
		return nil, err
	}
	return &api, nil
}

// recover registers the bucket plan.Dataset already holds (sharing.s3.recover
// with this resource's name and owner) and returns the recovered row.
func (r *S3BucketResource) recover(ctx context.Context, plan *S3BucketModel) (*bucketAPI, error) {
	raw, err := r.client.Call(ctx, "sharing.s3.recover", []map[string]any{{
		"dataset":        plan.Dataset.ValueString(),
		"name_override":  plan.Name.ValueString(),
		"owner_override": plan.Owner.ValueString(),
	}})
	if err != nil {
		return nil, err
	}
	var results []struct {
		Dataset string     `json:"dataset"`
		Bucket  *bucketAPI `json:"bucket"`
		Error   *string    `json:"error"`
	}
	if err := json.Unmarshal(raw, &results); err != nil {
		return nil, fmt.Errorf("parse recover response: %w", err)
	}
	if len(results) != 1 {
		return nil, fmt.Errorf("sharing.s3.recover returned %d results for one dataset", len(results))
	}
	if results[0].Error != nil {
		return nil, fmt.Errorf("dataset %s: %s", results[0].Dataset, *results[0].Error)
	}
	if results[0].Bucket == nil {
		return nil, fmt.Errorf("dataset %s: not recovered and no reason given", results[0].Dataset)
	}
	return results[0].Bucket, nil
}

func (r *S3BucketResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan S3BucketModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var api *bucketAPI
	if plan.RecoverExisting.ValueBool() {
		recovered, err := r.recover(ctx, &plan)
		if err != nil {
			resp.Diagnostics.AddError("Recover S3 bucket failed", errText(err))
			return
		}
		// The backup restored the bucket's old settings; bring the rest of
		// the configuration across as an update of what differs.
		var prior S3BucketModel
		resp.Diagnostics.Append(prior.fromAPI(ctx, recovered)...)
		if resp.Diagnostics.HasError() {
			return
		}
		payload, d := plan.updatePayload(ctx, &prior, false)
		resp.Diagnostics.Append(d...)
		if resp.Diagnostics.HasError() {
			return
		}
		api = recovered
		if len(payload) > 0 {
			raw, err := r.client.Call(ctx, "sharing.s3.update", recovered.ID, payload)
			if err != nil {
				resp.Diagnostics.AddError("Update recovered S3 bucket failed",
					fmt.Sprintf("bucket %d was recovered from %s but the remaining settings could not be applied: %s",
						recovered.ID, recovered.Dataset, errText(err)))
				return
			}
			api = &bucketAPI{}
			if err := json.Unmarshal(raw, api); err != nil {
				resp.Diagnostics.AddError("Parse update response", err.Error())
				return
			}
		}
	} else {
		payload, d := plan.createPayload(ctx)
		resp.Diagnostics.Append(d...)
		if resp.Diagnostics.HasError() {
			return
		}
		raw, err := r.client.Call(ctx, "sharing.s3.create", payload)
		if err != nil {
			resp.Diagnostics.AddError("Create S3 bucket failed", errText(err))
			return
		}
		api = &bucketAPI{}
		if err := json.Unmarshal(raw, api); err != nil {
			resp.Diagnostics.AddError("Parse create response", err.Error())
			return
		}
	}
	resp.Diagnostics.Append(plan.fromAPI(ctx, api)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(planmod.RecordManaged(ctx, req.Config, resp.Private, resetAttrs...)...)
	resp.Diagnostics.Append(listing.SetIdentity(ctx, resp.Identity, plan.ID.ValueInt64())...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *S3BucketResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state S3BucketModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	api, err := r.getInstance(ctx, state.ID.ValueInt64())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Read S3 bucket failed", errText(err))
		return
	}
	resp.Diagnostics.Append(state.fromAPI(ctx, api)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(listing.SetIdentity(ctx, resp.Identity, state.ID.ValueInt64())...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// forceDisableVersioning is the one destructive call this resource makes.
// It runs only when ModifyPlan has let a versioning ENABLED/SUSPENDED -> OFF
// plan through, which needs force_disable_versioning = true in the
// configuration.
func (r *S3BucketResource) forceDisableVersioning(ctx context.Context, id int64) error {
	_, err := r.client.Call(ctx, "sharing.s3.force_disable_versioning", id)
	return err
}

func (r *S3BucketResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state S3BucketModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = state.ID
	id := plan.ID.ValueInt64()
	forceOff := versioningOn(state.Versioning.ValueString()) && plan.Versioning.ValueString() == versioningOff
	if forceOff && !plan.ForceDisableVersioning.ValueBool() {
		// ModifyPlan refuses this; a second guard in case the plan was built
		// by an older provider or the flag was removed between plan and apply.
		resp.Diagnostics.AddError("Versioning cannot return to OFF",
			"force_disable_versioning = true is required to destroy the bucket's object versions.")
		return
	}
	payload, d := plan.updatePayload(ctx, &state, forceOff)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	if forceOff {
		if err := r.forceDisableVersioning(ctx, id); err != nil {
			resp.Diagnostics.AddError("Disable S3 bucket versioning failed", errText(err))
			return
		}
		// The call cleared snapshot_versions; an unchanged-looking plan value
		// still has to be sent so the server ends at the planned selection.
		if _, ok := payload["snapshot_versions"]; !ok && !plan.SnapshotVersions.IsUnknown() {
			var sv []string
			if !plan.SnapshotVersions.IsNull() {
				resp.Diagnostics.Append(plan.SnapshotVersions.ElementsAs(ctx, &sv, false)...)
			}
			if len(sv) > 0 {
				payload["snapshot_versions"] = sv
			}
		}
	}
	var api *bucketAPI
	if len(payload) > 0 {
		raw, err := r.client.Call(ctx, "sharing.s3.update", id, payload)
		if err != nil {
			resp.Diagnostics.AddError("Update S3 bucket failed", errText(err))
			return
		}
		api = &bucketAPI{}
		if err := json.Unmarshal(raw, api); err != nil {
			resp.Diagnostics.AddError("Parse update response", err.Error())
			return
		}
	} else {
		var err error
		if api, err = r.getInstance(ctx, id); err != nil {
			resp.Diagnostics.AddError("Read S3 bucket failed", errText(err))
			return
		}
	}
	resp.Diagnostics.Append(plan.fromAPI(ctx, api)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(listing.SetIdentity(ctx, resp.Identity, id)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *S3BucketResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state S3BucketModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, err := r.client.Call(ctx, "sharing.s3.delete", state.ID.ValueInt64()); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Delete S3 bucket failed", errText(err))
		return
	}
	resp.Diagnostics.AddWarning("S3 bucket deregistered, data left in place",
		fmt.Sprintf("Bucket %q was deregistered from the S3 service; its dataset %s and every object in it remain on "+
			"TrueNAS. Destroy the dataset yourself if the data is no longer wanted, or register it again with a "+
			"truenas_s3_bucket that sets recover_existing = true.", state.Name.ValueString(), state.Dataset.ValueString()))
}

func (r *S3BucketResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, idDiags := listing.ImportInt64(ctx, req)
	resp.Diagnostics.Append(idDiags...)
	if resp.Diagnostics.HasError() {
		return
	}
	api, err := r.getInstance(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError("Import S3 bucket failed", errText(err))
		return
	}
	var state S3BucketModel
	state.ForceDisableVersioning = types.BoolNull()
	state.RecoverExisting = types.BoolNull()
	resp.Diagnostics.Append(state.fromAPI(ctx, api)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(listing.SetIdentity(ctx, resp.Identity, id)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
