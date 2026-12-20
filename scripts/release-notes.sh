#!/usr/bin/env bash
# Copyright TrueNAS 2026
# SPDX-License-Identifier: MPL-2.0
#
# Print the CHANGELOG.md section for one release, for use as the GitHub
# release notes. The release workflow passes the output to GoReleaser
# (--release-notes), and the same script backfills older releases.
#
#   scripts/release-notes.sh v1.11.0            # notes to stdout
#   scripts/release-notes.sh v1.11.0 CHANGELOG.md
#
# The section is everything after the "## [X.Y.Z] - DATE" heading up to the
# next "## [" heading or the closing HTML comment, with leading and trailing
# blank lines trimmed. Exits non-zero, printing nothing, when the version has
# no section or the section is empty, so a release cannot ship blank notes.
set -euo pipefail

tag=${1:?usage: release-notes.sh vX.Y.Z [CHANGELOG.md]}
file=${2:-CHANGELOG.md}
version=${tag#v}

if [ ! -r "$file" ]; then
  echo "release-notes: cannot read $file" >&2
  exit 1
fi

notes=$(awk -v ver="$version" '
  BEGIN { head = "## [" ver "]" }
  index($0, "## [") == 1 {
    if (found) exit
    if (index($0, head) == 1) { found = 1; next }
  }
  found && /^<!--/ { exit }
  found { print }
  END { if (!found) exit 2 }
' "$file") || {
  echo "release-notes: no \"## [$version]\" section in $file" >&2
  exit 1
}

# Trim leading and trailing blank lines.
notes=$(printf '%s\n' "$notes" | sed -e '/./,$!d' | sed -e ':a' -e '/^\n*$/{$d;N;ba' -e '}')

if [ -z "${notes//[[:space:]]/}" ]; then
  echo "release-notes: the \"## [$version]\" section in $file is empty" >&2
  exit 1
fi

printf '%s\n' "$notes"
