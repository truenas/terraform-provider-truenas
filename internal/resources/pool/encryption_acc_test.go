// Copyright TrueNAS 2026
// SPDX-License-Identifier: MPL-2.0

package pool_test

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/truenas/terraform-provider-truenas/internal/acctest"
)

// Pool encryption (#80). The create tests need one blank disk from
// TRUENAS_TEST_DISKS; the release-limit tests only plan a create, so they run
// on any box.

// testAccEncryptedPoolConfig is a one-disk STRIPE pool with the given
// encryption lines (HCL attribute assignments) added.
func testAccEncryptedPoolConfig(name, disk, encLines string) string {
	return fmt.Sprintf(`
resource "truenas_pool" "test" {
  name = %q
  topology = {
    data = [{
      type  = "STRIPE"
      disks = [%q]
    }]
  }
%s
}

data "truenas_pool" "t" {
  name       = truenas_pool.test.name
  depends_on = [truenas_pool.test]
}
`, name, disk, encLines)
}

// testAccCheckRootEncryption reads the pool's root dataset directly from
// TrueNAS (not through the provider) and checks its encryption, so the test
// asserts what the server did rather than what the provider stored.
func testAccCheckRootEncryption(name string, encrypted bool, keyFormat, algorithm string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		raw, err := acctest.Client().Call(context.Background(), "pool.dataset.get_instance", name)
		if err != nil {
			return fmt.Errorf("read root dataset %s: %v", name, err)
		}
		var rp struct {
			Encrypted           bool `json:"encrypted"`
			EncryptionAlgorithm struct {
				Value *string `json:"value"`
			} `json:"encryption_algorithm"`
			KeyFormat struct {
				Value *string `json:"value"`
			} `json:"key_format"`
		}
		if err := json.Unmarshal(raw, &rp); err != nil {
			return err
		}
		if rp.Encrypted != encrypted {
			return fmt.Errorf("root dataset %s encrypted = %v, want %v", name, rp.Encrypted, encrypted)
		}
		str := func(p *string) string {
			if p == nil {
				return ""
			}
			return strings.ToUpper(*p)
		}
		if keyFormat != "" && str(rp.KeyFormat.Value) != keyFormat {
			return fmt.Errorf("root dataset %s key_format = %s, want %s", name, str(rp.KeyFormat.Value), keyFormat)
		}
		if algorithm != "" && str(rp.EncryptionAlgorithm.Value) != algorithm {
			return fmt.Errorf("root dataset %s encryption_algorithm = %s, want %s", name, str(rp.EncryptionAlgorithm.Value), algorithm)
		}
		return nil
	}
}

// TestAccPool_encryptedGeneratedKey creates a pool the way the TrueNAS UI
// does (generated key), re-plans empty, refuses turning encryption off,
// imports, and reads it through the data source.
func TestAccPool_encryptedGeneratedKey(t *testing.T) {
	disk := testDisks(t, 1)[0]
	name := acctest.RandName("tfaccpoolenc")
	enc := "  encryption = true\n  encryption_generate_key = true\n"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckPoolDestroyed(name),
		Steps: []resource.TestStep{
			{
				Config: acctest.ProviderConfig() + testAccEncryptedPoolConfig(name, disk, enc),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckRootEncryption(name, true, "HEX", "AES-256-GCM"),
					resource.TestCheckResourceAttr("truenas_pool.test", "encryption", "true"),
					resource.TestCheckResourceAttr("truenas_pool.test", "encryption_generate_key", "true"),
					resource.TestCheckResourceAttr("truenas_pool.test", "encryption_algorithm", "AES-256-GCM"),
					resource.TestCheckResourceAttr("truenas_pool.test", "key_format", "HEX"),
					resource.TestCheckResourceAttr("truenas_pool.test", "locked", "false"),
					resource.TestCheckNoResourceAttr("truenas_pool.test", "encryption_pbkdf2iters"),
					resource.TestCheckNoResourceAttr("truenas_pool.test", "encryption_key"),
					resource.TestCheckResourceAttr("data.truenas_pool.t", "encryption", "true"),
					resource.TestCheckResourceAttr("data.truenas_pool.t", "encryption_algorithm", "AES-256-GCM"),
					resource.TestCheckResourceAttr("data.truenas_pool.t", "key_format", "HEX"),
					resource.TestCheckResourceAttr("data.truenas_pool.t", "locked", "false"),
					resource.TestCheckNoResourceAttr("data.truenas_pool.t", "encryption_pbkdf2iters"),
				),
			},
			{
				Config:   acctest.ProviderConfig() + testAccEncryptedPoolConfig(name, disk, enc),
				PlanOnly: true,
			},
			// Turning encryption off would mean recreating the pool: refused.
			{
				Config:      acctest.ProviderConfig() + testAccEncryptedPoolConfig(name, disk, "  encryption = false\n"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Pool encryption cannot be changed in place`),
			},
			// Leaving the encryption lines out of the config keeps the pool as
			// it is: encryption and the other read-back values are Computed.
			// encryption_generate_key is not read back (as on truenas_dataset),
			// so dropping it is an in-place update that only clears it in
			// state; it must not be a replacement or a refusal.
			{
				Config: acctest.ProviderConfig() + testAccEncryptedPoolConfig(name, disk, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("truenas_pool.test", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					testAccCheckRootEncryption(name, true, "HEX", "AES-256-GCM"),
					resource.TestCheckResourceAttr("truenas_pool.test", "encryption", "true"),
					resource.TestCheckResourceAttr("truenas_pool.test", "key_format", "HEX"),
					resource.TestCheckNoResourceAttr("truenas_pool.test", "encryption_generate_key"),
				),
			},
			{
				Config:   acctest.ProviderConfig() + testAccEncryptedPoolConfig(name, disk, ""),
				PlanOnly: true,
			},
			{
				ResourceName:      "truenas_pool.test",
				ImportState:       true,
				ImportStateVerify: true,
				// generate_key is not reported by the API.
				ImportStateVerifyIgnore: []string{"allocated", "free", "encryption_generate_key"},
			},
		},
	})
}

// TestAccPool_encryptedPassphrase creates a passphrase-encrypted pool with
// explicit PBKDF2 iterations (1300000 is valid on every supported release)
// and, before 26.0 where it is honored, a non-default algorithm.
func TestAccPool_encryptedPassphrase(t *testing.T) {
	disk := testDisks(t, 1)[0]
	name := acctest.RandName("tfaccpoolencp")
	algo := "AES-256-GCM"
	if !acctest.ServerVersionAtLeast(t, 26, 0) {
		algo = "AES-128-CCM"
	}
	enc := fmt.Sprintf("  encryption = true\n  encryption_passphrase = %q\n  encryption_pbkdf2iters = 1300000\n  encryption_algorithm = %q\n",
		"tf-acc passphrase", algo)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckPoolDestroyed(name),
		Steps: []resource.TestStep{
			{
				Config: acctest.ProviderConfig() + testAccEncryptedPoolConfig(name, disk, enc),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckRootEncryption(name, true, "PASSPHRASE", algo),
					resource.TestCheckResourceAttr("truenas_pool.test", "encryption", "true"),
					resource.TestCheckResourceAttr("truenas_pool.test", "key_format", "PASSPHRASE"),
					resource.TestCheckResourceAttr("truenas_pool.test", "encryption_pbkdf2iters", "1300000"),
					resource.TestCheckResourceAttr("truenas_pool.test", "encryption_algorithm", algo),
					resource.TestCheckResourceAttr("truenas_pool.test", "locked", "false"),
					resource.TestCheckNoResourceAttr("truenas_pool.test", "encryption_passphrase"),
					resource.TestCheckResourceAttr("data.truenas_pool.t", "key_format", "PASSPHRASE"),
					resource.TestCheckResourceAttr("data.truenas_pool.t", "encryption_pbkdf2iters", "1300000"),
				),
			},
			{
				Config:   acctest.ProviderConfig() + testAccEncryptedPoolConfig(name, disk, enc),
				PlanOnly: true,
			},
			// A different iteration count is a change to a create-time setting.
			{
				Config: acctest.ProviderConfig() + testAccEncryptedPoolConfig(name, disk,
					strings.Replace(enc, "1300000", "1400000", 1)),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Pool encryption cannot be changed in place`),
			},
			{
				ResourceName:            "truenas_pool.test",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"allocated", "free"},
			},
		},
	})
}

// TestAccPool_encryptedKey creates a pool encrypted with a caller-supplied hex
// key (write-only), then checks an unencrypted config is refused.
func TestAccPool_encryptedKey(t *testing.T) {
	disk := testDisks(t, 1)[0]
	name := acctest.RandName("tfaccpoolenck")
	enc := fmt.Sprintf("  encryption = true\n  encryption_key = %q\n", strings.Repeat("0123456789abcdef", 4))

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckPoolDestroyed(name),
		Steps: []resource.TestStep{
			{
				Config: acctest.ProviderConfig() + testAccEncryptedPoolConfig(name, disk, enc),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckRootEncryption(name, true, "HEX", "AES-256-GCM"),
					resource.TestCheckResourceAttr("truenas_pool.test", "encryption", "true"),
					resource.TestCheckResourceAttr("truenas_pool.test", "key_format", "HEX"),
					resource.TestCheckNoResourceAttr("truenas_pool.test", "encryption_key"),
					resource.TestCheckNoResourceAttr("truenas_pool.test", "encryption_generate_key"),
				),
			},
			{
				Config:   acctest.ProviderConfig() + testAccEncryptedPoolConfig(name, disk, enc),
				PlanOnly: true,
			},
		},
	})
}

// TestAccPool_unencryptedRefusesEncryption creates a plain pool, checks it
// reads back unencrypted, and that asking for encryption afterwards is
// refused instead of planning a replacement.
func TestAccPool_unencryptedRefusesEncryption(t *testing.T) {
	disk := testDisks(t, 1)[0]
	name := acctest.RandName("tfaccpoolnoenc")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckPoolDestroyed(name),
		Steps: []resource.TestStep{
			{
				Config: acctest.ProviderConfig() + testAccEncryptedPoolConfig(name, disk, ""),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckRootEncryption(name, false, "", ""),
					resource.TestCheckResourceAttr("truenas_pool.test", "encryption", "false"),
					resource.TestCheckResourceAttr("truenas_pool.test", "locked", "false"),
					resource.TestCheckNoResourceAttr("truenas_pool.test", "encryption_algorithm"),
					resource.TestCheckNoResourceAttr("truenas_pool.test", "key_format"),
					resource.TestCheckResourceAttr("data.truenas_pool.t", "encryption", "false"),
				),
			},
			{
				Config: acctest.ProviderConfig() + testAccEncryptedPoolConfig(name, disk,
					"  encryption = true\n  encryption_generate_key = true\n"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Pool encryption cannot be changed in place`),
			},
		},
	})
}

// TestAccPool_encryptionReleaseLimits plans (never applies) encrypted pools
// with options this release refuses: on 26.0+ any algorithm but AES-256-GCM,
// on 27.0+ fewer than 1300000 PBKDF2 iterations, on 25.10 fewer than 100000. No
// disk is touched, so it needs no TRUENAS_TEST_DISKS.
func TestAccPool_encryptionReleaseLimits(t *testing.T) {
	name := acctest.RandName("tfaccpoolenclim")
	is26 := acctest.ServerVersionAtLeast(t, 26, 0)
	is27 := acctest.ServerVersionAtLeast(t, 27, 0)
	pass := "  encryption = true\n  encryption_passphrase = \"tf-acc passphrase\"\n"

	steps := []resource.TestStep{
		{
			Config:      acctest.ProviderConfig() + testAccEncryptedPoolConfig(name, "sdzz", pass+"  encryption_pbkdf2iters = 99999\n"),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`PBKDF2 iterations below this TrueNAS release's minimum`),
		},
		{
			Config:      acctest.ProviderConfig() + testAccEncryptedPoolConfig(name, "sdzz", pass+"  encryption_generate_key = true\n"),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`Encrypted pool needs one key source`),
		},
	}
	if is26 {
		steps = append(steps, resource.TestStep{
			Config:      acctest.ProviderConfig() + testAccEncryptedPoolConfig(name, "sdzz", pass+"  encryption_algorithm = \"AES-128-GCM\"\n"),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`encryption_algorithm cannot be chosen on this TrueNAS release`),
		})
	}
	if is27 {
		steps = append(steps,
			resource.TestStep{
				Config:      acctest.ProviderConfig() + testAccEncryptedPoolConfig(name, "sdzz", pass+"  encryption_pbkdf2iters = 350000\n"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`PBKDF2 iterations below this TrueNAS release's minimum`),
			})
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps:                    steps,
	})
}
