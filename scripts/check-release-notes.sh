#!/usr/bin/env bash
# Copyright TrueNAS 2026
# SPDX-License-Identifier: MPL-2.0
#
# Check that a published GitHub release carries the notes it was given.
# Runs in the release workflow after GoReleaser: v1.11.1 shipped with an empty
# release body although GoReleaser exited 0, because `changelog: disable`
# made it skip reading the --release-notes file.
#
#   scripts/check-release-notes.sh v1.11.1 /path/to/release-notes.md
#
# Compares the release body with the notes file, ignoring carriage returns and
# leading/trailing blank lines. Exits non-zero, with both lengths, when they
# differ. gh must be on PATH and GITHUB_TOKEN set; GITHUB_REPOSITORY picks the
# repo (gh falls back to the checkout's remote when it is unset).
set -euo pipefail

tag=${1:?usage: check-release-notes.sh vX.Y.Z NOTES_FILE}
notes=${2:?usage: check-release-notes.sh vX.Y.Z NOTES_FILE}

repo_args=()
[ -n "${GITHUB_REPOSITORY:-}" ] && repo_args=(--repo "$GITHUB_REPOSITORY")

# Strip CRs, then drop leading and trailing blank lines.
norm() { tr -d '\r' | sed -e '/./,$!d' | sed -e ':a' -e '/^\n*$/{$d;N;ba' -e '}'; }

want=$(norm < "$notes")
got=$(gh release view "$tag" "${repo_args[@]}" --json body --jq .body | norm)

if [ -z "$want" ]; then
  echo "check-release-notes: notes file $notes is empty" >&2
  exit 1
fi
if [ "$got" != "$want" ]; then
  echo "check-release-notes: release $tag body (${#got} chars) does not match $notes (${#want} chars)" >&2
  exit 1
fi
echo "release $tag notes OK (${#got} chars)"
