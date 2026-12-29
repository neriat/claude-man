#!/bin/sh
# Release the version in .claude-plugin/plugin.json: tag this commit, upload
# the plugin zip to GitHub, then point marketplace.json at that zip.
set -eu
cd "$(dirname "$0")/.."

owner=neriat
repo=$owner/claude-man
version=$(jq -r .version .claude-plugin/plugin.json)
tag=v$version
zip=dist/cman-$version.zip
GH_TOKEN=$(gh auth token --user "$owner")
export GH_TOKEN
git_auth() { git -c credential.helper= -c credential.helper='!gh auth git-credential' "$@"; }

[ "$(git branch --show-current)" = main ] || { echo "release from main" >&2; exit 1; }
[ -z "$(git status --porcelain)" ] || { echo "commit your changes first" >&2; exit 1; }
if git rev-parse -q --verify "refs/tags/$tag" >/dev/null; then
  echo "$tag already exists; raise the version in plugin.json" >&2
  exit 1
fi

make test package
git tag -a "$tag" -m "cman $version"
git_auth push origin main "$tag"
gh release create "$tag" "$zip" --repo "$repo" --verify-tag --title "$tag" --generate-notes

# A private release file can only be downloaded through its API address.
url=$(gh release view "$tag" --repo "$repo" --json assets --jq '.assets[0].apiUrl')
sha=$(shasum -a 256 "$zip" | cut -d' ' -f1)
jq --arg url "$url" --arg sha "$sha" \
  '.plugins[0].source = {source: "archive", url: $url, sha256: $sha}' \
  .claude-plugin/marketplace.json > dist/marketplace.json
cp dist/marketplace.json .claude-plugin/marketplace.json
git commit -qm "chore: point marketplace at $tag" .claude-plugin/marketplace.json
git_auth push origin main
