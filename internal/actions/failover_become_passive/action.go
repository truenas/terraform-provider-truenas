// Copyright TrueNAS 2026
// SPDX-License-Identifier: MPL-2.0

// Package failover_become_passive implements the truenas_failover_become_passive
// lifecycle action: a controlled failover of a TrueNAS Enterprise HA pair.
package failover_become_passive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/action/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/truenas/terraform-provider-truenas/internal/client"
)

var _ action.Action = &Action{}
var _ action.ActionWithConfigure = &Action{}

// Action fails an HA pair over: failover.become_passive on the active node,
// then waits for the other node to take over.
type Action struct{ client *client.Client }

// New returns the action.
func New() action.Action { return &Action{} }

type model struct {
	Timeout     types.Int64 `tfsdk:"timeout"`
	WaitForPeer types.Bool  `tfsdk:"wait_for_peer"`
}

const (
	defaultTimeout = 900 // seconds
	pollInterval   = 5 * time.Second
	callTimeout    = 20 * time.Second
)

func (a *Action) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_failover_become_passive"
}

func (a *Action) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Fails a TrueNAS Enterprise HA pair over (failover.become_passive). The active controller the " +
			"provider is connected to, normally through the virtual IP, hands over by rebooting itself: TrueNAS " +
			"implements become_passive as a hard reset of the active node so the pool can never be imported on " +
			"both controllers at once. The standby imports the pools, takes the virtual IPs and becomes MASTER; " +
			"the rebooted node returns as BACKUP a few minutes later. Every service on the pair is interrupted " +
			"for the takeover. The action refuses to run unless failover is licensed, the connected node is " +
			"MASTER and failover is not administratively disabled (the standby would take the IPs but not the " +
			"pools), and it fails if the other node has not become MASTER within timeout. Terraform 1.14 or " +
			"later. See the \"Data Safety\" guide.",
		Attributes: map[string]schema.Attribute{
			"timeout": schema.Int64Attribute{
				Optional: true,
				Description: "Seconds to wait for the takeover (and, with wait_for_peer, for the rebooted node to come " +
					"back as BACKUP). Default 900.",
				Validators: []validator.Int64{int64validator.AtLeast(30)},
			},
			"wait_for_peer": schema.BoolAttribute{
				Optional: true,
				Description: "Also wait until the rebooted controller reports BACKUP again and failover.disabled.reasons on " +
					"the new MASTER is empty (the controllers finish syncing a minute or two after the peer returns), so " +
					"the pair is fully redundant when the action returns. Default true. Set false to return as soon as " +
					"the new MASTER has imported the pools, while the pair is still serving from one controller.",
			},
		},
	}
}

func (a *Action) Configure(_ context.Context, req action.ConfigureRequest, resp *action.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("expected *client.Client, got %T", req.ProviderData))
		return
	}
	a.client = c
}

// settings reads the configuration with its defaults applied.
func settings(m model) (time.Duration, bool) {
	timeout := time.Duration(defaultTimeout) * time.Second
	if !m.Timeout.IsNull() && !m.Timeout.IsUnknown() {
		timeout = time.Duration(m.Timeout.ValueInt64()) * time.Second
	}
	waitPeer := true
	if !m.WaitForPeer.IsNull() && !m.WaitForPeer.IsUnknown() {
		waitPeer = m.WaitForPeer.ValueBool()
	}
	return timeout, waitPeer
}

// haState is what the action watches on the node it is connected to.
type haState struct {
	Status  string
	Node    string
	Reasons []string
}

func (a *Action) readState(ctx context.Context) (*haState, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var st haState
	raw, err := a.client.CallRead(ctx, "failover.status")
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &st.Status); err != nil {
		return nil, fmt.Errorf("parse failover.status: %w", err)
	}
	if raw, err = a.client.CallRead(ctx, "failover.node"); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &st.Node); err != nil {
		return nil, fmt.Errorf("parse failover.node: %w", err)
	}
	if raw, err = a.client.CallRead(ctx, "failover.disabled.reasons"); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &st.Reasons); err != nil {
		return nil, fmt.Errorf("parse failover.disabled.reasons: %w", err)
	}
	return &st, nil
}

// isServerRejection reports whether err is the server refusing the call
// (a JSON-RPC error with a real code), as opposed to the connection going
// away because the node it ran on is rebooting: the client reports that as
// an APIError with Code 0 ("connection closed: ..."), seen live on the X10
// pair where the node dropped the socket before answering.
func isServerRejection(err error) bool {
	var apiErr *client.APIError
	return errors.As(err, &apiErr) && apiErr.Code != 0
}

func (a *Action) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
	var cfg model
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	timeout, waitPeer := settings(cfg)
	progress := func(msg string) {
		if resp.SendProgress != nil {
			resp.SendProgress(action.InvokeProgressEvent{Message: msg})
		}
	}

	// Pre-checks, all against the node we are connected to.
	raw, err := a.client.CallRead(ctx, "failover.licensed")
	if err != nil {
		resp.Diagnostics.AddError("Failover pre-check failed", "failover.licensed: "+err.Error())
		return
	}
	var licensed bool
	if err := json.Unmarshal(raw, &licensed); err != nil || !licensed {
		resp.Diagnostics.AddError("Failover not licensed",
			"The connected TrueNAS is not licensed for Enterprise HA (failover.licensed is false), so there is no other controller to fail over to.")
		return
	}
	raw, err = a.client.CallRead(ctx, "failover.config")
	if err != nil {
		resp.Diagnostics.AddError("Failover pre-check failed", "failover.config: "+err.Error())
		return
	}
	var fc struct {
		Disabled bool `json:"disabled"`
	}
	if err := json.Unmarshal(raw, &fc); err != nil {
		resp.Diagnostics.AddError("Failover pre-check failed", "parse failover.config: "+err.Error())
		return
	}
	if fc.Disabled {
		resp.Diagnostics.AddError("Failover is administratively disabled",
			"failover.config.disabled is true. The standby ignores failover events in that state: it would take the virtual IPs "+
				"but import no pool and start no fenced, leaving the pair faulted. Enable failover (truenas_failover_config disabled = false) first.")
		return
	}
	before, err := a.readState(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Failover pre-check failed", err.Error())
		return
	}
	if before.Status != "MASTER" {
		resp.Diagnostics.AddError("Connected node is not the active controller",
			fmt.Sprintf("failover.status on the connected node (%s) is %s, not MASTER. Connect the provider to the pair's "+
				"virtual IP, or to the active controller, to fail over.", before.Node, before.Status))
		return
	}
	if len(before.Reasons) > 0 {
		resp.Diagnostics.AddError("Failover is not possible right now",
			fmt.Sprintf("failover.disabled.reasons on node %s: %s. Clear them before failing over.", before.Node, strings.Join(before.Reasons, ", ")))
		return
	}

	progress(fmt.Sprintf("Node %s is MASTER; calling failover.become_passive (the node reboots itself).", before.Node))
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	_, callErr := a.client.Call(callCtx, "failover.become_passive")
	cancel()
	if callErr != nil && isServerRejection(callErr) {
		resp.Diagnostics.AddError("failover.become_passive refused", callErr.Error())
		return
	}
	// Any other error (connection closed, timeout) is the node going down,
	// which is the expected course; the takeover below is the proof.

	deadline := time.Now().Add(timeout)
	var took time.Duration
	start := time.Now()
	var now *haState
	for {
		if time.Now().After(deadline) {
			detail := fmt.Sprintf("no controller other than %s reported MASTER within %s", before.Node, timeout)
			if callErr != nil {
				detail += "; failover.become_passive returned: " + callErr.Error()
			}
			if now != nil {
				detail += fmt.Sprintf("; last seen status=%s node=%s reasons=%v", now.Status, now.Node, now.Reasons)
			}
			resp.Diagnostics.AddError("Failover did not complete", detail+". Check failover.status on both controllers.")
			return
		}
		if err := sleepCtx(ctx, pollInterval); err != nil {
			resp.Diagnostics.AddError("Failover interrupted", err.Error())
			return
		}
		now, err = a.readState(ctx)
		if err != nil {
			continue // connection moving with the virtual IP; keep polling
		}
		if now.Status == "MASTER" && now.Node != before.Node {
			if took == 0 {
				took = time.Since(start).Round(time.Second)
				progress(fmt.Sprintf("Node %s is MASTER after %s; waiting for it to settle.", now.Node, took))
			}
			if len(now.Reasons) == 0 {
				break
			}
		}
	}
	progress(fmt.Sprintf("Takeover complete: node %s is MASTER with no disabled reasons (%s).", now.Node, time.Since(start).Round(time.Second)))
	// Without wait_for_peer the caller accepts a pair that is serving from
	// one controller; REM_* reasons will appear when the peer returns.

	if !waitPeer {
		return
	}
	progress(fmt.Sprintf("Waiting for node %s to return as BACKUP.", before.Node))
	for {
		if time.Now().After(deadline) {
			resp.Diagnostics.AddWarning("Rebooted controller not back yet",
				fmt.Sprintf("Node %s is MASTER, but node %s had not reported BACKUP within %s. The pair is serving from one "+
					"controller until it returns; check failover.status on it.", now.Node, before.Node, timeout))
			return
		}
		if err := sleepCtx(ctx, pollInterval); err != nil {
			resp.Diagnostics.AddError("Failover interrupted", err.Error())
			return
		}
		cctx, cancel := context.WithTimeout(ctx, callTimeout)
		raw, err := a.client.CallRead(cctx, "failover.call_remote", "failover.status")
		cancel()
		if err != nil {
			continue // peer still booting
		}
		var peer string
		if json.Unmarshal(raw, &peer) == nil && peer == "BACKUP" {
			progress(fmt.Sprintf("Node %s is BACKUP again (%s); waiting for the pair to finish syncing.", before.Node, time.Since(start).Round(time.Second)))
			break
		}
	}
	// Once the peer is reachable the master reports REM_* reasons about it
	// (REM_FAILOVER_ONGOING, REM_SYSTEM_DATASET_MIGRATION_IN_PROGRESS) until
	// its post-failover work is done; seen live on the X10 pair. The pair
	// is redundant only when that list is empty again.
	for {
		if time.Now().After(deadline) {
			resp.Diagnostics.AddWarning("Pair still settling",
				fmt.Sprintf("Node %s is MASTER and node %s is BACKUP, but failover.disabled.reasons was still %v after %s. "+
					"Failover stays unavailable until it clears; check both controllers.", now.Node, before.Node, now.Reasons, timeout))
			return
		}
		if err := sleepCtx(ctx, pollInterval); err != nil {
			resp.Diagnostics.AddError("Failover interrupted", err.Error())
			return
		}
		st, err := a.readState(ctx)
		if err != nil {
			continue
		}
		now = st
		if now.Status == "MASTER" && len(now.Reasons) == 0 {
			progress(fmt.Sprintf("Pair redundant: node %s MASTER, node %s BACKUP, no disabled reasons (%s total).", now.Node, before.Node, time.Since(start).Round(time.Second)))
			return
		}
	}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
