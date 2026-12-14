// Copyright TrueNAS 2026
// SPDX-License-Identifier: MPL-2.0

package privilege

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
)

// predefinedRolesOnlyMajor is the first TrueNAS major release whose
// privilege.create/privilege.update accept only the predefined group roles.
// Probed live 2026-12-14 on 27.0.0 and 28.0.0-MASTER+20261213: any other
// role name fails with "[EINVAL] privilege_create.roles.0: Using custom
// privilege sets is deprecated and will be removed in TrueNAS 28. Only the
// predefined group roles may be granted." (the message names 28, but
// 27.0.0 already enforces it). TrueNAS 25.10.7 still accepts fine-grained
// roles such as SHARING_READ.
const predefinedRolesOnlyMajor = 27

// roleAPI is one element of the privilege.roles response. The four
// predefined group roles (FULL_ADMIN, READONLY_ADMIN, SHARING_ADMIN,
// REPLICATION_ADMIN) report "builtin": false; every fine-grained role
// reports "builtin": true. Observed identically on 25.10.7, 27.0.0 and
// 28.0.0-MASTER, so the flag is the stable way to tell the two apart
// rather than a hard-coded name list.
type roleAPI struct {
	Name    string `json:"name"`
	Builtin bool   `json:"builtin"`
}

// predefinedRoleNames returns the sorted names of the roles a 27.0+ server
// lets a privilege grant: those privilege.roles reports with
// "builtin": false.
func predefinedRoleNames(catalog []roleAPI) []string {
	names := make([]string, 0, 4)
	for _, r := range catalog {
		if !r.Builtin {
			names = append(names, r.Name)
		}
	}
	sort.Strings(names)
	return names
}

// unsupportedRoles returns, in configuration order, every configured role
// that is not in allowed.
func unsupportedRoles(configured, allowed []string) []string {
	ok := make(map[string]struct{}, len(allowed))
	for _, a := range allowed {
		ok[a] = struct{}{}
	}
	var bad []string
	for _, r := range configured {
		if _, found := ok[r]; !found {
			bad = append(bad, r)
		}
	}
	return bad
}

// rolesRestrictedDiagnostic builds the attribute error reported when a
// configuration grants fine-grained roles to a server that only accepts
// the predefined ones.
func rolesRestrictedDiagnostic(version string, bad, allowed []string) diag.Diagnostic {
	return diag.NewAttributeErrorDiagnostic(
		path.Root("roles"),
		"Fine-grained roles are not supported on TrueNAS 27.0 or later",
		fmt.Sprintf("TrueNAS %s only lets a privilege grant the predefined group roles (%s). "+
			"Fine-grained roles are deprecated and refused from TrueNAS 27.0 on. "+
			"Not accepted: %s. Replace them with the predefined role that covers the access needed, "+
			"or target a pre-27.0 server.",
			version, strings.Join(allowed, ", "), strings.Join(bad, ", ")),
	)
}

// checkRolesForRelease refuses, before the API does, any role a 27.0+
// server will reject, so the user sees which roles are the problem and
// which ones the server accepts instead of the API's generic message
// pointing at roles.0. Below 27.0 it does nothing. A failure to read the
// version or the role catalog is not fatal here: the API call that follows
// produces its own error.
func (r *PrivilegeResource) checkRolesForRelease(ctx context.Context, roles []string, diags *diag.Diagnostics) {
	if len(roles) == 0 {
		return
	}
	restricted, err := r.client.VersionAtLeast(ctx, predefinedRolesOnlyMajor, 0)
	if err != nil || !restricted {
		return
	}
	raw, err := r.client.CallRead(ctx, "privilege.roles")
	if err != nil {
		return
	}
	var catalog []roleAPI
	if err := json.Unmarshal(raw, &catalog); err != nil {
		return
	}
	allowed := predefinedRoleNames(catalog)
	if len(allowed) == 0 {
		return
	}
	if bad := unsupportedRoles(roles, allowed); len(bad) > 0 {
		version, _ := r.client.ServerVersion(ctx)
		diags.Append(rolesRestrictedDiagnostic(version, bad, allowed))
	}
}
