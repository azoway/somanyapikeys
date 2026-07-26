#!/usr/bin/env bash
# Extract one version's section from CHANGELOG.md for use as a release body.
#
# Usage: scripts/changelog-section.sh v0.6.0 [changelog-path]
#
# Prints the lines between "## [v0.6.0]" and the next "## [" heading, dropping
# the link-reference block at the end of the file. Exits non-zero when the
# version has no section, so a release cannot silently ship without notes.
set -euo pipefail

version="${1:?usage: changelog-section.sh <version> [changelog]}"
changelog="${2:-CHANGELOG.md}"

if [[ ! -f "$changelog" ]]; then
  echo "changelog-section: $changelog not found" >&2
  exit 1
fi

section="$(awk -v want="## [${version}]" '
  index($0, want) == 1 { found = 1; next }
  found && /^## \[/     { exit }
  found                 { print }
' "$changelog")"

# Trim leading/blank and trailing blank lines.
section="$(printf '%s\n' "$section" | sed -e '/./,$!d' -e :a -e '/^\n*$/{$d;N;ba' -e '}')"

if [[ -z "$section" ]]; then
  echo "changelog-section: no section for ${version} in ${changelog}" >&2
  exit 1
fi

printf '%s\n' "$section"
