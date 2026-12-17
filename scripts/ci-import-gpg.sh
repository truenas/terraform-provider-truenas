#!/usr/bin/env bash
# Import the release signing key into the CI runner's GnuPG and preset its
# passphrase in gpg-agent, so GoReleaser's `signs` step (gpg --batch
# --local-user $GPG_FINGERPRINT --detach-sign) runs without a prompt.
#
# Replaces the crazy-max/ghaction-import-gpg action: the one job that handles
# the signing key now runs only code from this repository.
#
# Inputs (environment):
#   GPG_PRIVATE_KEY  armored private key (secrets.GPG_PRIVATE_KEY)
#   PASSPHRASE       its passphrase (secrets.PASSPHRASE); may be empty
#   GNUPGHOME        optional keyring location (defaults to ~/.gnupg)
#   GITHUB_OUTPUT    when set, "fingerprint=<fpr>" is appended for later steps
#
# Fails before GoReleaser runs if the key does not import, the passphrase
# cannot be preset, or a test signature does not verify.
set -euo pipefail
umask 077

: "${GPG_PRIVATE_KEY:?GPG_PRIVATE_KEY is not set}"
PASSPHRASE="${PASSPHRASE:-}"
export GNUPGHOME="${GNUPGHOME:-$HOME/.gnupg}"
mkdir -p "$GNUPGHOME"
chmod 700 "$GNUPGHOME"

# gpg-agent must accept preset passphrases; restart it so the config applies.
cat > "$GNUPGHOME/gpg-agent.conf" <<'CONF'
allow-preset-passphrase
default-cache-ttl 7200
max-cache-ttl 7200
CONF
gpgconf --kill gpg-agent 2>/dev/null || true
gpg-connect-agent /bye >/dev/null

printf '%s\n' "$GPG_PRIVATE_KEY" | gpg --batch --quiet --import

# The fingerprint of the (single) imported primary key.
FINGERPRINT=$(gpg --batch --with-colons --list-secret-keys | awk -F: '$1 == "fpr" { print $10; exit }')
if [ -z "$FINGERPRINT" ]; then
  echo "no secret key found after import" >&2
  exit 1
fi

# Preset the passphrase for every keygrip (primary and subkeys): gpg-agent
# wants it as hex. A key without a passphrase needs no preset, and the agent
# refuses an empty one ("passphrase is required"), so skip it then.
if [ -n "$PASSPHRASE" ]; then
  HEX=$(printf '%s' "$PASSPHRASE" | od -An -tx1 | tr -d ' \n')
  while read -r GRIP; do
    [ -n "$GRIP" ] || continue
    OUT=$(gpg-connect-agent "PRESET_PASSPHRASE $GRIP -1 $HEX" /bye)
    case "$OUT" in
      *OK*) ;;
      *) echo "PRESET_PASSPHRASE failed for keygrip $GRIP: $OUT" >&2; exit 1 ;;
    esac
  done < <(gpg --batch --with-colons --with-keygrip --list-secret-keys | awk -F: '$1 == "grp" { print $10 }')
fi

# Prove the key signs without a prompt before anything is released.
TEST=$(mktemp)
trap 'rm -f "$TEST" "$TEST.sig"' EXIT
echo "signing test" > "$TEST"
gpg --batch --local-user "$FINGERPRINT" --output "$TEST.sig" --detach-sign "$TEST"
gpg --batch --verify "$TEST.sig" "$TEST" 2>/dev/null

echo "imported signing key $FINGERPRINT"
if [ -n "${GITHUB_OUTPUT:-}" ]; then
  echo "fingerprint=$FINGERPRINT" >> "$GITHUB_OUTPUT"
fi
