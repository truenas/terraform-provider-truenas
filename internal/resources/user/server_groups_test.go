// Copyright TrueNAS 2026
// SPDX-License-Identifier: MPL-2.0

package user

import (
	"context"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestExtraGroups(t *testing.T) {
	for _, tc := range []struct {
		server, kept, want []int64
	}{
		{[]int64{545, 3001}, []int64{3001}, []int64{545}},
		{[]int64{3001}, []int64{3001}, nil},
		{nil, []int64{3001}, nil},
		{[]int64{545, 3001, 3002}, nil, []int64{545, 3001, 3002}},
	} {
		if got := extraGroups(tc.server, tc.kept); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("extraGroups(%v, %v) = %v, want %v", tc.server, tc.kept, got, tc.want)
		}
	}
}

func TestMergeGroups(t *testing.T) {
	got := mergeGroups([]int64{3001, 3002}, []int64{545, 3001})
	if want := []int64{3001, 3002, 545}; !reflect.DeepEqual(got, want) {
		t.Errorf("mergeGroups = %v, want %v", got, want)
	}
	if got := mergeGroups([]int64{}, nil); len(got) != 0 {
		t.Errorf("empty merge = %v", got)
	}
}

// fakePrivate is an in-memory privatestate.ProviderData stand-in.
type fakePrivate map[string][]byte

func (f fakePrivate) GetKey(_ context.Context, k string) ([]byte, diag.Diagnostics) { return f[k], nil }
func (f fakePrivate) SetKey(_ context.Context, k string, v []byte) diag.Diagnostics {
	f[k] = v
	return nil
}

func TestRememberRecallServerGroups(t *testing.T) {
	ctx := context.Background()
	p := fakePrivate{}
	api := &userAPI{Groups: []int64{545, 3001}}
	m := &UserModel{Groups: types.ListValueMust(types.Int64Type, []attr.Value{types.Int64Value(3001)})}
	if d := rememberServerGroups(ctx, p, api, m); d.HasError() {
		t.Fatal(d)
	}
	if got := recallServerGroups(ctx, p); !reflect.DeepEqual(got, []int64{545}) {
		t.Errorf("recall = %v, want [545]", got)
	}
	// Nothing stored (state written before this key existed): nil, and the
	// update then sends the configured list as before.
	if got := recallServerGroups(ctx, fakePrivate{}); got != nil {
		t.Errorf("recall on empty private = %v, want nil", got)
	}
	// A nil private (framework gives none) is tolerated.
	var nilPrivate *fakePtr
	if got := recallServerGroups(ctx, nilPrivate); got != nil {
		t.Errorf("recall on nil private = %v", got)
	}
	if d := rememberServerGroups(ctx, nilPrivate, api, m); d != nil {
		t.Errorf("remember on nil private returned diagnostics: %v", d)
	}
}

// fakePtr is a pointer type implementing privateData so a typed nil can be
// passed, as the framework may do.
type fakePtr struct{}

func (*fakePtr) GetKey(context.Context, string) ([]byte, diag.Diagnostics) { return nil, nil }
func (*fakePtr) SetKey(context.Context, string, []byte) diag.Diagnostics   { return nil }
