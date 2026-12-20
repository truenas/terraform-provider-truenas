// Copyright TrueNAS 2026
// SPDX-License-Identifier: MPL-2.0

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/truenas/terraform-provider-truenas/internal/client"
	"github.com/truenas/terraform-provider-truenas/internal/listing"
)

var _ resource.Resource = &AppResource{}
var _ resource.ResourceWithImportState = &AppResource{}
var _ resource.ResourceWithIdentity = &AppResource{}

// AppResource manages a single TrueNAS app (Docker-based, TrueNAS 24.10+).
type AppResource struct{ client *client.Client }

// NewResource returns a new AppResource.
func NewResource() resource.Resource { return &AppResource{} }

func (r *AppResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_app"
}

func (r *AppResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = resourceSchema()
}

func (r *AppResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = listing.StringIDIdentitySchema()
}

func (r *AppResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// injectComposeSecrets deep-merges the write-only Compose overlay
// (custom_compose_config_string_wo, read from config) into the payload's
// custom_compose_config_string. The overlay is never stored. (#34)
func injectComposeSecrets(payload map[string]any, cfg *AppModel) diag.Diagnostics {
	var diags diag.Diagnostics
	if cfg.ComposeSecretsWO.IsNull() || cfg.ComposeSecretsWO.IsUnknown() || cfg.ComposeSecretsWO.ValueString() == "" {
		return diags
	}
	base, _ := payload["custom_compose_config_string"].(string)
	merged, err := mergeComposeOverlay(base, cfg.ComposeSecretsWO.ValueString())
	if err != nil {
		diags.AddError("Invalid custom_compose_config_string_wo",
			"the write-only Compose overlay could not be merged into custom_compose_config_string")
		return diags
	}
	payload["custom_compose_config_string"] = merged
	return diags
}

// getConfigRaw fetches the live, fully-resolved app configuration via
// app.config as raw JSON, so callers that need exact numeric precision (Compose
// reconciliation, #34) can decode it with json.Number.
func (r *AppResource) getConfigRaw(ctx context.Context, name string) (json.RawMessage, error) {
	return r.client.CallRead(ctx, "app.config", name)
}

// getConfig fetches the live app configuration decoded as a generic object, for
// catalog `values` projection onto the user's key shape (#33).
func (r *AppResource) getConfig(ctx context.Context, name string) (map[string]any, error) {
	raw, err := r.getConfigRaw(ctx, name)
	if err != nil {
		return nil, err
	}
	var cfg map[string]any
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

// getInstance fetches a single app by name via app.get_instance (sync call).
func (r *AppResource) getInstance(ctx context.Context, name string) (*appAPI, error) {
	raw, err := r.client.CallRead(ctx, "app.get_instance", name)
	if err != nil {
		return nil, err
	}
	var api appAPI
	if err := json.Unmarshal(raw, &api); err != nil {
		return nil, err
	}
	return &api, nil
}

const (
	settleTimeout  = 10 * time.Minute
	settleInterval = 3 * time.Second
	// settleStable is how long RUNNING must hold before an app that should
	// run counts as running. While a container's restart policy brings it
	// back after a failed start, TrueNAS reports RUNNING for a moment on each
	// restart (about 1.5 s on 25.10 and 28.0, up to 6 s on 27.0, measured)
	// between CRASHED, or STOPPED on 25.10.
	settleStable = 15 * time.Second
)

// getInstanceSettled reads the app once it has settled, up to settleTimeout.
// It always waits while the app is DEPLOYING (#28). When wantRunning it waits
// until the app has been RUNNING for settleStable without interruption: a
// container that exits during startup is restarted by its restart policy, and
// reading the app back in that window contradicted a planned running = true
// and failed the apply with "inconsistent result" although the change had gone
// through (#79). An app not settled by the deadline is returned as read; the
// callers report it.
func (r *AppResource) getInstanceSettled(ctx context.Context, name string, wantRunning bool) (*appAPI, error) {
	return settleApp(ctx, func(ctx context.Context) (*appAPI, error) { return r.getInstance(ctx, name) },
		wantRunning, settleTimeout, settleInterval, settleStable)
}

// settleApp polls get until the app has settled (see getInstanceSettled),
// the timeout passes or get fails.
func settleApp(ctx context.Context, get func(context.Context) (*appAPI, error), wantRunning bool, timeout, interval, stable time.Duration) (*appAPI, error) {
	deadline := time.Now().Add(timeout)
	var runningSince time.Time
	for {
		api, err := get(ctx)
		if err != nil {
			return api, err
		}
		now := time.Now()
		switch {
		case !wantRunning:
			if api.State != "DEPLOYING" {
				return api, nil
			}
		case api.State == "RUNNING":
			if runningSince.IsZero() {
				runningSince = now
			}
			if now.Sub(runningSince) >= stable {
				return api, nil
			}
		default:
			runningSince = time.Time{}
		}
		if now.After(deadline) {
			return api, nil
		}
		select {
		case <-ctx.Done():
			return api, ctx.Err()
		case <-time.After(interval):
		}
	}
}

// wantsRunning reports whether the plan asks for the app to run.
func wantsRunning(m *AppModel) bool {
	return !m.Running.IsNull() && !m.Running.IsUnknown() && m.Running.ValueBool()
}

// notRunningError is the diagnostic for an app that should run but is not
// RUNNING once the wait is over. The change itself went through.
func notRunningError(name, state, after string) (string, string) {
	return "App not running after " + after,
		fmt.Sprintf("The %s succeeded, but app %q reports state %s instead of RUNNING after waiting up to %s "+
			"(running = true). Its containers may have failed to start: check the app's logs on TrueNAS "+
			"(Apps, then the app's workload logs). Once it runs, a new plan shows no changes; while it does "+
			"not, the next apply starts it again.", after, name, state, settleTimeout)
}

func (r *AppResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan AppModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	payload, diags := plan.createPayload()
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	var cfg AppModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(injectComposeSecrets(payload, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if _, err := r.client.CallJob(ctx, "app.create", payload); err != nil {
		resp.Diagnostics.AddError("Failed to create app", err.Error())
		return
	}

	name := plan.Name.ValueString()
	api, err := r.getInstanceSettled(ctx, name, wantsRunning(&plan))
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddError("App create read-back failed", fmt.Sprintf("app %q was not found after creation (create may have failed silently): %s", name, err.Error()))
			return
		}
		resp.Diagnostics.AddError("Read-back failed", err.Error())
		return
	}

	// If the plan explicitly requests the app be stopped, and it is
	// currently running (apps typically start automatically on create),
	// stop it and re-read.
	if !plan.Running.IsNull() && !plan.Running.IsUnknown() && !plan.Running.ValueBool() && api.State == "RUNNING" {
		if _, err := r.client.CallJob(ctx, "app.stop", name); err != nil {
			resp.Diagnostics.AddError("Failed to stop app", err.Error())
			return
		}
		api, err = r.getInstanceSettled(ctx, name, false)
		if err != nil {
			resp.Diagnostics.AddError("Read-back failed", err.Error())
			return
		}
	}

	// If the plan explicitly requests the app be running and it is still
	// STOPPED after the wait, start it and re-read. One that stayed CRASHED
	// is not started again: that would not change the outcome.
	if wantsRunning(&plan) && api.State == "STOPPED" {
		if _, err := r.client.CallJob(ctx, "app.start", name); err != nil {
			resp.Diagnostics.AddError("Failed to start app", err.Error())
			return
		}
		api, err = r.getInstanceSettled(ctx, name, true)
		if err != nil {
			resp.Diagnostics.AddError("Read-back failed", err.Error())
			return
		}
	}

	// values/custom_compose_config_string/catalog_app are never echoed back
	// by the API (write-only). responseToModel does not touch them, so the
	// plan's values are preserved in state as-is.
	wanted := wantsRunning(&plan)
	responseToModel(api, &plan)
	resp.Diagnostics.Append(listing.SetIdentity(ctx, resp.Identity, plan.ID.ValueString())...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	// The app exists: its state is saved above so it is not orphaned, and
	// the error marks it for attention instead of a misleading
	// "inconsistent result".
	if wanted && api.State != "RUNNING" {
		summary, detail := notRunningError(name, api.State, "create")
		resp.Diagnostics.AddError(summary, detail)
	}
}

func (r *AppResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state AppModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Use Name (not ID) for the lookup: after ImportState only "name" is
	// populated in state, so relying on ID here would break import.
	// ID and Name always carry the same value for this resource.
	api, err := r.getInstance(ctx, state.Name.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			// While Docker is stopped or restarting, app.get_instance reports
			// every app as not found. Only a not-found with Docker running
			// means the app is gone; otherwise keep the prior state (B-044).
			if status, serr := r.dockerStatus(ctx); serr != nil || status != dockerRunning {
				resp.Diagnostics.AddWarning("App state not refreshed",
					fmt.Sprintf("TrueNAS reports app %q as not found, but Docker is not running (%s), so the app "+
						"may still exist. The previous state is kept; refresh again once Docker is running.",
						state.Name.ValueString(), dockerStatusText(status, serr)))
				return
			}
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Read app failed", err.Error())
		return
	}

	// ComposeYAML/CatalogApp are not echoed back by the API; responseToModel
	// preserves them. Values IS reconciled below for drift detection.
	responseToModel(api, &state)

	if state.CustomApp.ValueBool() {
		// Custom app: app.config returns the Compose document verbatim as an
		// object. Reconcile custom_compose_config_string so drift (an edit made
		// in the UI/API) is detected, and the Compose input is populated on
		// import. Read failures are surfaced rather than treated as verified;
		// the message never includes Compose contents (they may hold secrets). (#34)
		raw, err := r.getConfigRaw(ctx, state.Name.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Read app failed",
				"could not read the live app configuration to detect Compose drift: "+err.Error())
			return
		}
		// With the write-only overlay in use, project the live Compose onto only
		// the base string's keys so the overlay's secret keys are not read back
		// into state; otherwise reconcile the whole document.
		reconcile := reconcileComposeConfig
		if state.usesComposeSecretsWO() {
			reconcile = reconcileComposeProjected
		}
		newYAML, equal, rerr := reconcile(state.ComposeYAML.ValueString(), raw)
		if rerr != nil {
			resp.Diagnostics.AddError("Read app failed", rerr.Error())
			return
		}
		if !equal {
			state.ComposeYAML = types.StringValue(newYAML)
		}
	} else if !state.Values.IsNull() && state.Values.ValueString() != "" {
		// Catalog app: reconcile `values`, projected onto the keys the user set,
		// so drift in those keys is detected without chart defaults / ix_* showing
		// as noise (#33). Only when the user manages values (non-empty).
		if cfg, err := r.getConfig(ctx, state.Name.ValueString()); err == nil {
			state.Values = types.StringValue(projectConfigOntoUserShape(state.Values.ValueString(), cfg))
		}
	}
	resp.Diagnostics.Append(listing.SetIdentity(ctx, resp.Identity, state.ID.ValueString())...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *AppResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan AppModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var state AppModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := plan.Name.ValueString()

	// version changed -> app.upgrade (must run before app.update / read-back,
	// otherwise the read-back overwrites plan.Version with the old value and
	// Terraform aborts with "Provider produced inconsistent result after
	// apply").
	upgrade := needsUpgrade(&plan, &state)
	if upgrade && state.Version.ValueString() == versionLatest {
		// State holds "latest", not the installed version: skip the upgrade
		// when the app already runs the version now configured.
		api, err := r.getInstance(ctx, name)
		if err != nil {
			resp.Diagnostics.AddError("Read app failed", err.Error())
			return
		}
		upgrade = api.Version != plan.Version.ValueString()
	}
	if upgrade {
		if _, err := r.client.CallJob(ctx, "app.upgrade", name, map[string]any{
			"app_version": plan.Version.ValueString(),
		}); err != nil {
			resp.Diagnostics.AddError("Failed to upgrade app", err.Error())
			return
		}
	}

	// values or compose config changed -> app.update. Also re-send when the
	// write-only Compose overlay version changed (the base string is unchanged
	// then, so the other conditions would miss a rotated secret).
	if !plan.Values.Equal(state.Values) || !plan.ComposeYAML.Equal(state.ComposeYAML) ||
		!plan.ComposeSecretsWOVersion.Equal(state.ComposeSecretsWOVersion) {
		updatePayload, diags := plan.updatePayload()
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		var cfg AppModel
		resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
		if resp.Diagnostics.HasError() {
			return
		}
		resp.Diagnostics.Append(injectComposeSecrets(updatePayload, &cfg)...)
		if resp.Diagnostics.HasError() {
			return
		}
		if len(updatePayload) > 0 {
			if _, err := r.client.CallJob(ctx, "app.update", name, updatePayload); err != nil {
				resp.Diagnostics.AddError("Failed to update app", err.Error())
				return
			}
		}
	}

	// running state changed -> app.start / app.stop
	if !plan.Running.IsNull() && !plan.Running.IsUnknown() && !plan.Running.Equal(state.Running) {
		if plan.Running.ValueBool() {
			if _, err := r.client.CallJob(ctx, "app.start", name); err != nil {
				resp.Diagnostics.AddError("Failed to start app", err.Error())
				return
			}
		} else {
			if _, err := r.client.CallJob(ctx, "app.stop", name); err != nil {
				resp.Diagnostics.AddError("Failed to stop app", err.Error())
				return
			}
		}
	}

	wanted := wantsRunning(&plan)
	api, err := r.getInstanceSettled(ctx, name, wanted)
	if err != nil {
		resp.Diagnostics.AddError("Read-back failed", err.Error())
		return
	}

	responseToModel(api, &plan)
	resp.Diagnostics.Append(listing.SetIdentity(ctx, resp.Identity, plan.ID.ValueString())...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	if wanted && api.State != "RUNNING" {
		summary, detail := notRunningError(name, api.State, "update")
		resp.Diagnostics.AddError(summary, detail)
	}
}

func (r *AppResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state AppModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	_, err := r.client.CallJob(ctx, "app.delete", state.ID.ValueString(), map[string]any{
		"remove_images":     true,
		"remove_ix_volumes": false,
	})
	if err != nil && client.IsNotFound(err) {
		// Not found while Docker is down does not mean the app is gone
		// (B-044): fail rather than drop an app that still exists.
		if status, serr := r.dockerStatus(ctx); serr != nil || status != dockerRunning {
			resp.Diagnostics.AddError("Failed to delete app",
				fmt.Sprintf("TrueNAS reports app %q as not found, but Docker is not running (%s), so the app "+
					"may still exist. Start Docker and run the destroy again.",
					state.ID.ValueString(), dockerStatusText(status, serr)))
		}
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to delete app", err.Error())
		return
	}
}

// dockerRunning is the docker.status value when the Docker service is up.
const dockerRunning = "RUNNING"

// dockerStatus returns docker.status's "status" (RUNNING, STOPPED,
// INITIALIZING, PENDING, FAILED, UNCONFIGURED, ...).
func (r *AppResource) dockerStatus(ctx context.Context) (string, error) {
	raw, err := r.client.CallRead(ctx, "docker.status")
	if err != nil {
		return "", err
	}
	var st struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		return "", err
	}
	return st.Status, nil
}

// dockerStatusText describes a dockerStatus result for a diagnostic.
func dockerStatusText(status string, err error) string {
	if err != nil {
		return "docker.status failed: " + err.Error()
	}
	return "docker.status is " + status
}

func (r *AppResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, idDiags := listing.ImportString(ctx, req)
	resp.Diagnostics.Append(idDiags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), id)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
	resp.Diagnostics.Append(listing.SetIdentity(ctx, resp.Identity, id)...)
}
