// Copyright TrueNAS 2026
// SPDX-License-Identifier: MPL-2.0

package pool

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// encModel returns a minimal pool model (one STRIPE vdev, nothing else set)
// for the encryption tests; the zero value of every other attribute is null.
func encModel(t *testing.T) *PoolModel {
	t.Helper()
	ctx := context.Background()
	disks, d := types.ListValueFrom(ctx, types.StringType, []string{"sdb"})
	if d.HasError() {
		t.Fatal(d)
	}
	data, d := types.ListValueFrom(ctx, vdevObjectType, []VdevModel{{Type: types.StringValue("STRIPE"), Disks: disks}})
	if d.HasError() {
		t.Fatal(d)
	}
	empty := types.ListNull(types.StringType)
	return &PoolModel{
		Name:     types.StringValue("encpool"),
		Topology: TopologyModel{Data: data, Log: types.ListNull(vdevObjectType), Cache: empty, Spare: empty},
	}
}

func TestApiPayload_encryption(t *testing.T) {
	ctx := context.Background()

	m := encModel(t)
	p, d := m.apiPayload(ctx, testResolver())
	if d.HasError() {
		t.Fatal(d)
	}
	if _, ok := p["encryption"]; ok {
		t.Errorf("unencrypted pool: payload has encryption: %v", p["encryption"])
	}
	if _, ok := p["encryption_options"]; ok {
		t.Errorf("unencrypted pool: payload has encryption_options: %v", p["encryption_options"])
	}

	m.Encryption = types.BoolValue(false)
	p, _ = m.apiPayload(ctx, testResolver())
	if _, ok := p["encryption_options"]; ok {
		t.Errorf("encryption = false: payload has encryption_options: %v", p["encryption_options"])
	}

	m = encModel(t)
	m.Encryption = types.BoolValue(true)
	m.EncryptionGenerateKey = types.BoolValue(true)
	m.EncryptionAlgorithm = types.StringValue("AES-128-GCM")
	m.EncryptionPBKDF2Iters = types.Int64Unknown() // Computed, unset in config
	p, _ = m.apiPayload(ctx, testResolver())
	if p["encryption"] != true {
		t.Errorf("encryption = %v, want true", p["encryption"])
	}
	want := map[string]any{"generate_key": true, "algorithm": "AES-128-GCM"}
	if got := p["encryption_options"]; !reflect.DeepEqual(got, want) {
		t.Errorf("encryption_options = %v, want %v", got, want)
	}

	m.EncryptionAlgorithm = types.StringUnknown()
	m.EncryptionPBKDF2Iters = types.Int64Value(2000000)
	m.EncryptionGenerateKey = types.BoolNull()
	p, _ = m.apiPayload(ctx, testResolver())
	want = map[string]any{"pbkdf2iters": int64(2000000)}
	if got := p["encryption_options"]; !reflect.DeepEqual(got, want) {
		t.Errorf("encryption_options = %v, want %v", got, want)
	}
}

func TestInjectPoolEncryption(t *testing.T) {
	key := strings.Repeat("ab", 32)
	cases := []struct {
		name       string
		eo         map[string]any
		key, pass  types.String
		fixedAlgo  bool
		want       map[string]any
		wantNoOpts bool
	}{
		{name: "no encryption leaves payload alone", eo: nil, key: types.StringValue(key), pass: types.StringNull(), wantNoOpts: true},
		{name: "key added", eo: map[string]any{"algorithm": "AES-256-GCM"}, key: types.StringValue(key), pass: types.StringNull(),
			want: map[string]any{"algorithm": "AES-256-GCM", "key": key}},
		{name: "passphrase added", eo: map[string]any{}, key: types.StringNull(), pass: types.StringValue("correct horse"),
			want: map[string]any{"passphrase": "correct horse"}},
		{name: "27.0 drops algorithm", eo: map[string]any{"algorithm": "AES-256-GCM", "generate_key": true},
			key: types.StringNull(), pass: types.StringNull(), fixedAlgo: true, want: map[string]any{"generate_key": true}},
		{name: "unknown secret not sent", eo: map[string]any{}, key: types.StringUnknown(), pass: types.StringNull(),
			want: map[string]any{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := map[string]any{"name": "x"}
			if c.eo != nil {
				p["encryption_options"] = c.eo
			}
			injectPoolEncryption(p, c.key, c.pass, c.fixedAlgo)
			got, ok := p["encryption_options"]
			if c.wantNoOpts {
				if ok {
					t.Fatalf("encryption_options added: %v", got)
				}
				return
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("encryption_options = %v, want %v", got, c.want)
			}
		})
	}
}

// rootJSON mirrors the pool.dataset.get_instance shapes read live on 25.10,
// 27.0 and 28.0.
func rootJSON(encrypted, locked bool, algo, keyFormat, iters string) []byte {
	prop := func(v string) map[string]any {
		if v == "" {
			return map[string]any{"value": nil}
		}
		return map[string]any{"value": v, "parsed": strings.ToLower(v), "source": "NONE"}
	}
	b, _ := json.Marshal(map[string]any{
		"encrypted": encrypted, "locked": locked,
		"encryption_algorithm": prop(algo), "key_format": prop(keyFormat), "pbkdf2iters": prop(iters),
		"deduplication": map[string]any{"value": "OFF", "source": "DEFAULT"},
		"checksum":      map[string]any{"value": "ON", "source": "DEFAULT"},
	})
	return b
}

func TestEncryptionValues(t *testing.T) {
	cases := []struct {
		name string
		raw  []byte
		want rootEncryption
	}{
		{"unencrypted", rootJSON(false, false, "", "", "0"), rootEncryption{
			Encryption: types.BoolValue(false), Algorithm: types.StringNull(), PBKDF2Iters: types.Int64Null(),
			KeyFormat: types.StringNull(), Locked: types.BoolValue(false)}},
		{"hex key reads pbkdf2iters 0 as null", rootJSON(true, false, "AES-256-GCM", "HEX", "0"), rootEncryption{
			Encryption: types.BoolValue(true), Algorithm: types.StringValue("AES-256-GCM"), PBKDF2Iters: types.Int64Null(),
			KeyFormat: types.StringValue("HEX"), Locked: types.BoolValue(false)}},
		{"passphrase, locked", rootJSON(true, true, "AES-256-GCM", "PASSPHRASE", "1300000"), rootEncryption{
			Encryption: types.BoolValue(true), Algorithm: types.StringValue("AES-256-GCM"), PBKDF2Iters: types.Int64Value(1300000),
			KeyFormat: types.StringValue("PASSPHRASE"), Locked: types.BoolValue(true)}},
		{"lower-case values upper-cased", rootJSON(true, false, "aes-128-ccm", "passphrase", "350000"), rootEncryption{
			Encryption: types.BoolValue(true), Algorithm: types.StringValue("AES-128-CCM"), PBKDF2Iters: types.Int64Value(350000),
			KeyFormat: types.StringValue("PASSPHRASE"), Locked: types.BoolValue(false)}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var rp rootDatasetProps
			if err := json.Unmarshal(c.raw, &rp); err != nil {
				t.Fatal(err)
			}
			if got := rp.encryptionValues(); !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %+v\nwant %+v", got, c.want)
			}
		})
	}
}

func TestResolveUnknownRootProps(t *testing.T) {
	allUnknown := func(m *PoolModel) {
		m.Deduplication, m.Checksum = types.StringUnknown(), types.StringUnknown()
		m.EncryptionAlgorithm, m.KeyFormat = types.StringUnknown(), types.StringUnknown()
		m.EncryptionPBKDF2Iters = types.Int64Unknown()
		m.Locked = types.BoolUnknown()
	}

	// encryption omitted from config: nothing was sent, so the pool is not encrypted.
	m := encModel(t)
	allUnknown(m)
	m.Encryption = types.BoolUnknown()
	m.resolveUnknownRootProps(false)
	if m.Encryption.ValueBool() || !m.EncryptionAlgorithm.IsNull() || !m.KeyFormat.IsNull() ||
		!m.Deduplication.IsNull() || !m.EncryptionPBKDF2Iters.IsNull() || m.Locked.ValueBool() {
		t.Errorf("unencrypted: %+v", m)
	}

	// generated key: AES-256-GCM, HEX.
	m = encModel(t)
	allUnknown(m)
	m.Encryption = types.BoolValue(true)
	m.resolveUnknownRootProps(false)
	if m.EncryptionAlgorithm.ValueString() != "AES-256-GCM" || m.KeyFormat.ValueString() != "HEX" ||
		!m.EncryptionPBKDF2Iters.IsNull() || m.Locked.IsUnknown() {
		t.Errorf("key: %+v", m)
	}

	// passphrase, configured algorithm kept; pbkdf2iters stays null (release default unknown here).
	m = encModel(t)
	allUnknown(m)
	m.Encryption = types.BoolValue(true)
	m.EncryptionAlgorithm = types.StringValue("AES-192-GCM")
	m.resolveUnknownRootProps(true)
	if m.EncryptionAlgorithm.ValueString() != "AES-192-GCM" || m.KeyFormat.ValueString() != "PASSPHRASE" ||
		!m.EncryptionPBKDF2Iters.IsNull() {
		t.Errorf("passphrase: %+v", m)
	}
}

func diagSummaries(d diag.Diagnostics) []string {
	var out []string
	for _, e := range d.Errors() {
		out = append(out, e.Summary())
	}
	return out
}

func TestValidateEncryptionConfig(t *testing.T) {
	key := types.StringValue(strings.Repeat("0", 64))
	pass := types.StringValue("long enough")
	cases := []struct {
		name    string
		set     func(m *PoolModel)
		wantErr string
	}{
		{"nothing set", func(m *PoolModel) {}, ""},
		{"encryption false, generate_key false", func(m *PoolModel) {
			m.Encryption, m.EncryptionGenerateKey = types.BoolValue(false), types.BoolValue(false)
		}, ""},
		{"generate key", func(m *PoolModel) {
			m.Encryption, m.EncryptionGenerateKey = types.BoolValue(true), types.BoolValue(true)
		}, ""},
		{"key", func(m *PoolModel) { m.Encryption, m.EncryptionKey = types.BoolValue(true), key }, ""},
		{"passphrase with iters", func(m *PoolModel) {
			m.Encryption, m.EncryptionPassphrase, m.EncryptionPBKDF2Iters = types.BoolValue(true), pass, types.Int64Value(1300000)
		}, ""},
		{"no key source", func(m *PoolModel) { m.Encryption = types.BoolValue(true) }, "Encrypted pool needs one key source"},
		{"generate_key false is no key source", func(m *PoolModel) {
			m.Encryption, m.EncryptionGenerateKey = types.BoolValue(true), types.BoolValue(false)
		}, "Encrypted pool needs one key source"},
		{"two key sources", func(m *PoolModel) {
			m.Encryption, m.EncryptionKey, m.EncryptionPassphrase = types.BoolValue(true), key, pass
		}, "Encrypted pool needs one key source"},
		{"iters without passphrase", func(m *PoolModel) {
			m.Encryption, m.EncryptionGenerateKey, m.EncryptionPBKDF2Iters = types.BoolValue(true), types.BoolValue(true), types.Int64Value(1300000)
		}, "PBKDF2 iterations without a passphrase"},
		{"option without encryption", func(m *PoolModel) { m.EncryptionGenerateKey = types.BoolValue(true) },
			"Encryption option without encryption"},
		{"algorithm with encryption false", func(m *PoolModel) {
			m.Encryption, m.EncryptionAlgorithm = types.BoolValue(false), types.StringValue("AES-256-GCM")
		}, "Encryption option without encryption"},
		{"unknown key skips count", func(m *PoolModel) {
			m.Encryption, m.EncryptionKey = types.BoolValue(true), types.StringUnknown()
		}, ""},
		{"unknown encryption skips all", func(m *PoolModel) {
			m.Encryption, m.EncryptionKey, m.EncryptionPassphrase = types.BoolUnknown(), key, pass
		}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := encModel(t)
			c.set(m)
			got := diagSummaries(validateEncryptionConfig(m))
			if c.wantErr == "" {
				if len(got) > 0 {
					t.Errorf("unexpected errors %v", got)
				}
				return
			}
			if len(got) == 0 || got[0] != c.wantErr {
				t.Errorf("errors %v, want %q", got, c.wantErr)
			}
		})
	}
}

func TestEncryptionChanges(t *testing.T) {
	state := encModel(t)
	state.Encryption = types.BoolValue(true)
	state.EncryptionGenerateKey = types.BoolNull() // as after an import
	state.EncryptionAlgorithm = types.StringValue("AES-256-GCM")
	state.EncryptionPBKDF2Iters = types.Int64Null()

	cases := []struct {
		name string
		set  func(p *PoolModel)
		want int
	}{
		{"same", func(p *PoolModel) {}, 0},
		{"turn encryption off", func(p *PoolModel) { p.Encryption = types.BoolValue(false) }, 1},
		{"generate_key set after import only records it", func(p *PoolModel) { p.EncryptionGenerateKey = types.BoolValue(true) }, 0},
		{"algorithm changed", func(p *PoolModel) { p.EncryptionAlgorithm = types.StringValue("AES-128-GCM") }, 1},
		{"pbkdf2iters set where state has none", func(p *PoolModel) { p.EncryptionPBKDF2Iters = types.Int64Value(1300000) }, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			plan := *state
			c.set(&plan)
			if got := encryptionChanges(&plan, state).ErrorsCount(); got != c.want {
				t.Errorf("errors = %d, want %d", got, c.want)
			}
		})
	}

	// generate_key known on both sides and changed: refused.
	s2 := *state
	s2.EncryptionGenerateKey = types.BoolValue(true)
	p2 := s2
	p2.EncryptionGenerateKey = types.BoolValue(false)
	if encryptionChanges(&p2, &s2).ErrorsCount() != 1 {
		t.Error("generate_key true -> false not refused")
	}
}

func TestPBKDF2ReleaseErrors(t *testing.T) {
	cases := []struct {
		name  string
		iters types.Int64
		is27  bool
		want  int
	}{
		{"not set", types.Int64Null(), true, 0},
		{"unknown", types.Int64Unknown(), true, 0},
		{"25.10 at minimum", types.Int64Value(100000), false, 0},
		{"25.10 below minimum", types.Int64Value(99999), false, 1},
		{"27.0 with the 25.10 default", types.Int64Value(350000), true, 1},
		{"27.0 at minimum", types.Int64Value(1300000), true, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := encModel(t)
			m.Encryption = types.BoolValue(true)
			m.EncryptionPBKDF2Iters = c.iters
			if got := pbkdf2ReleaseErrors(m, c.is27).ErrorsCount(); got != c.want {
				t.Errorf("errors = %d, want %d", got, c.want)
			}
		})
	}
}
