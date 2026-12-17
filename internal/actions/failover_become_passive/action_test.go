// Copyright TrueNAS 2026
// SPDX-License-Identifier: MPL-2.0

package failover_become_passive

import (
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/truenas/terraform-provider-truenas/internal/client"
)

func TestSettings(t *testing.T) {
	timeout, wait := settings(model{Timeout: types.Int64Null(), WaitForPeer: types.BoolNull()})
	if timeout != 900*time.Second || !wait {
		t.Errorf("defaults: %v %v", timeout, wait)
	}
	timeout, wait = settings(model{Timeout: types.Int64Value(120), WaitForPeer: types.BoolValue(false)})
	if timeout != 120*time.Second || wait {
		t.Errorf("configured: %v %v", timeout, wait)
	}
}

func TestIsServerRejection(t *testing.T) {
	if !isServerRejection(&client.APIError{Code: 22, Message: "Failover must be enabled."}) {
		t.Error("an APIError is a server rejection")
	}
	if isServerRejection(errors.New("write failover.become_passive: connection closed")) {
		t.Error("a closed connection is the node rebooting, not a rejection")
	}
	if isServerRejection(&client.APIError{Code: 0, Message: "connection closed: read tcp ..."}) {
		t.Error("the client's Code-0 wrapper for a dropped connection is the node rebooting, not a rejection")
	}
	if isServerRejection(nil) {
		t.Error("nil")
	}
}
