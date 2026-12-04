#!/usr/bin/env bash
# Fails when a pull request adds or edits a changeset that bumps the minor or
# major version. Releases only bump the patch number, so configurations pinned
# to the current minor version, such as `~> 1.1.0`, keep getting every release.
#
# A maintainer can allow a minor or major release by adding the label named in
# the workflow; the workflow then sets BUMP_ALLOWED=true.
#
# Usage: check-changeset-bump.sh <base ref, such as origin/main>
set -euo pipefail

base_ref=${1:?usage: check-changeset-bump.sh <base ref>}
bump_allowed=${BUMP_ALLOWED:-false}
allow_label=${ALLOW_LABEL:-the bypass label}

changesets=$(git diff --name-only --diff-filter=AM "$base_ref...HEAD" -- '.changeset/*.md' | grep -v '^\.changeset/README\.md$' || true)
if [ -z "$changesets" ]; then
  echo "No changesets added or edited."
  exit 0
fi

# Prints the bump level the changeset's front matter gives this provider.
bump_level() {
  awk '
    /^---[[:space:]]*$/ { fences++; next }
    fences == 1 && /^[[:space:]]*["'\'']?terraform-provider-posthog["'\'']?[[:space:]]*:/ {
      sub(/^[^:]*:[[:space:]]*/, ""); sub(/[[:space:]]*$/, ""); print; exit
    }
  ' "$1"
}

found=false
while IFS= read -r changeset; do
  level=$(bump_level "$changeset")
  echo "$changeset: ${level:-no bump level}"
  case "$level" in
    minor|major)
      found=true
      if [ "$bump_allowed" = true ]; then
        echo "::notice file=$changeset::$level bump allowed by $allow_label."
      else
        echo "::error file=$changeset::This changeset bumps the $level version. Use patch: releases only bump the patch number, so configurations pinned to the current minor version keep getting updates. A maintainer can allow a $level release with $allow_label."
      fi
      ;;
  esac
done <<< "$changesets"

if [ "$found" = true ] && [ "$bump_allowed" != true ]; then
  exit 1
fi
