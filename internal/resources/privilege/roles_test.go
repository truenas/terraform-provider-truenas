// Copyright TrueNAS 2026
// SPDX-License-Identifier: MPL-2.0

package privilege

import (
	"reflect"
	"strings"
	"testing"
)

func TestPredefinedRoleNames(t *testing.T) {
	catalog := []roleAPI{
		{Name: "ACCOUNT_READ", Builtin: true},
		{Name: "SHARING_ADMIN", Builtin: false},
		{Name: "FULL_ADMIN", Builtin: false},
		{Name: "SHARING_READ", Builtin: true},
		{Name: "READONLY_ADMIN", Builtin: false},
		{Name: "REPLICATION_ADMIN", Builtin: false},
	}
	got := predefinedRoleNames(catalog)
	want := []string{"FULL_ADMIN", "READONLY_ADMIN", "REPLICATION_ADMIN", "SHARING_ADMIN"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("predefinedRoleNames = %v, want %v", got, want)
	}
	if got := predefinedRoleNames(nil); len(got) != 0 {
		t.Fatalf("predefinedRoleNames(nil) = %v, want empty", got)
	}
}

func TestUnsupportedRoles(t *testing.T) {
	allowed := []string{"FULL_ADMIN", "READONLY_ADMIN", "REPLICATION_ADMIN", "SHARING_ADMIN"}
	cases := []struct {
		name       string
		configured []string
		want       []string
	}{
		{"all predefined", []string{"READONLY_ADMIN", "SHARING_ADMIN"}, nil},
		{"empty", nil, nil},
		{"one fine-grained", []string{"READONLY_ADMIN", "SHARING_READ"}, []string{"SHARING_READ"}},
		{"keeps config order", []string{"SHARING_S3_WRITE", "FULL_ADMIN", "SHARING_READ"}, []string{"SHARING_S3_WRITE", "SHARING_READ"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := unsupportedRoles(tc.configured, allowed)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("unsupportedRoles(%v) = %v, want %v", tc.configured, got, tc.want)
			}
		})
	}
}

func TestRolesRestrictedDiagnostic(t *testing.T) {
	d := rolesRestrictedDiagnostic("27.0.0", []string{"SHARING_READ"},
		[]string{"FULL_ADMIN", "READONLY_ADMIN", "REPLICATION_ADMIN", "SHARING_ADMIN"})
	for _, want := range []string{"27.0.0", "SHARING_READ", "READONLY_ADMIN", "SHARING_ADMIN", "FULL_ADMIN", "REPLICATION_ADMIN"} {
		if !strings.Contains(d.Detail(), want) {
			t.Errorf("detail %q does not mention %q", d.Detail(), want)
		}
	}
	if !strings.Contains(d.Summary(), "27.0") {
		t.Errorf("summary %q does not name the release", d.Summary())
	}
}
