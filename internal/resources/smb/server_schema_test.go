// Copyright TrueNAS 2026
// SPDX-License-Identifier: MPL-2.0

package smb_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/truenas/terraform-provider-truenas/internal/acctest"
)

// serverAccepts reports whether the connected server's schema for method has
// field (see client.MethodAcceptsField). Skips without TF_ACC.
func serverAccepts(t *testing.T, method, field string) bool {
	t.Helper()
	acctest.PreCheck(t)
	accepts, known := acctest.Client().MethodAcceptsField(context.Background(), method, field)
	if !known {
		t.Fatalf("cannot read the %s schema from the server to decide on %q", method, field)
	}
	return accepts
}

// shareHasOption reports whether the connected server's sharing.smb schema
// still has option key. TrueNAS 28.0 builds removed streams; a test that
// sets it there is refused by the provider on purpose, so the configs below
// include such lines only where the server knows the field. Skips without
// TF_ACC like every other acceptance gate.
func shareHasOption(t *testing.T, key string) bool {
	t.Helper()
	return serverAccepts(t, "sharing.smb.create", key)
}

// streamsLine is the `streams = <v>` line for a share config, or nothing
// where the server has no streams option.
func streamsLine(t *testing.T, v bool) string {
	t.Helper()
	if !shareHasOption(t, "streams") {
		return ""
	}
	return fmt.Sprintf("  streams = %t\n", v)
}

// checkStreams asserts the flat streams attribute: the given value where the
// server has the option, unset where it does not.
func checkStreams(t *testing.T, n, want string) resource.TestCheckFunc {
	t.Helper()
	if !shareHasOption(t, "streams") {
		return resource.TestCheckNoResourceAttr(n, "streams")
	}
	return resource.TestCheckResourceAttr(n, "streams", want)
}
