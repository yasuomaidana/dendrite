#!/usr/bin/env bash
# Publishes the files in dist/ as the GitHub release of a tag; the notes are the tag's section of CHANGELOG.md.
# Usage: scripts/publish-release.sh vX.Y.Z   (needs `gh` with write access; .github/workflows/release.yml runs it)
# A release that already exists, for example one made by hand on the GitHub page, gets the files and the notes
# instead of failing the job, so a run can also be repeated. It is also taken out of draft and prerelease:
# `gh release create` leaves a draft when its upload fails, and `dendrite update` does not see either kind.
set -euo pipefail

tag=$1
version=${tag#v}
section=$(awk -v v="$version" 'index($0, "## [" v "]") == 1 {f=1; next} /^## \[/ {f=0} f' CHANGELOG.md)
[ -n "$section" ] || { echo "CHANGELOG.md has no [$version] section" >&2; exit 1; }
[ -n "$(ls -A dist 2> /dev/null)" ] || { echo "dist/ has no files to publish" >&2; exit 1; }
printf '%s\n' "$section" > notes.md

if gh release view "$tag" > /dev/null 2>&1; then
  gh release upload "$tag" dist/* --clobber
  gh release edit "$tag" --draft=false --prerelease=false --title "Dendrite $tag" --notes-file notes.md
else
  gh release create "$tag" dist/* --title "Dendrite $tag" --notes-file notes.md
fi
