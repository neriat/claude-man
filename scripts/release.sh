#!/bin/sh
# Release the version in .claude-plugin/plugin.json: tag this commit, upload
# the plugin zip to GitHub, then point marketplace.json at that zip.
# Each step first checks whether it is already done, so after a failure it is
# safe to run this again.
set -eu
cd "$(dirname "$0")/.."

owner=neriat
repo=$owner/claude-man
market=.claude-plugin/marketplace.json
version=$(jq -r .version .claude-plugin/plugin.json)
tag=v$version
name=cman-$version.zip
GH_TOKEN=$(gh auth token --user "$owner")
export GH_TOKEN

fail() { echo "release: $*" >&2; exit 1; }
git_auth() { git -c credential.helper= -c credential.helper='!gh auth git-credential' "$@"; }
# asset <field>: a field of the fully uploaded zip, or nothing.
asset() {
  gh release view "$tag" --repo "$repo" --json assets \
    --jq ".assets[] | select(.name == \"$name\" and .state == \"uploaded\") | .$1"
}

[ "$(git branch --show-current)" = main ] || fail "switch to main first"
[ -z "$(git status --porcelain)" ] || fail "commit your changes first"
git_auth fetch -q --tags origin main
git merge-base --is-ancestor FETCH_HEAD HEAD || fail "main is behind GitHub; pull first"

head=$(git rev-parse HEAD)
tagged=$(git rev-parse -q --verify "refs/tags/$tag^{commit}" || true)
if [ -z "$tagged" ]; then
  make test
  git tag -a "$tag" -m "cman $version"
elif [ "$tagged" != "$head" ]; then
  # Only this script's own marketplace commit may come after the tag.
  if [ "$(git rev-parse HEAD^)" = "$tagged" ] && [ "$(git diff --name-only HEAD^ HEAD)" = "$market" ]; then
    git_auth push origin main
    echo "$tag is released"
    exit 0
  fi
  fail "$tag is already used by an earlier commit; raise the version in plugin.json"
fi
git_auth push origin main "$tag"

# Listing, unlike viewing, tells "no such release" apart from a failed request.
releases=$(gh release list --repo "$repo" --limit 1000 --json tagName --jq '.[].tagName')
if ! printf '%s\n' "$releases" | grep -qxF "$tag"; then
  gh release create "$tag" --repo "$repo" --draft --verify-tag --title "$tag" --generate-notes
fi

url=$(asset apiUrl)
if [ -z "$url" ]; then
  make package
  # --clobber only replaces the remains of an interrupted upload here.
  gh release upload "$tag" "dist/$name" --repo "$repo" --clobber
  url=$(asset apiUrl)
fi
# GitHub's own checksum: rebuilding the zip gives a different one.
digest=$(asset digest)
sha=${digest#sha256:}
[ -n "$url" ] && [ "${#sha}" -eq 64 ] || fail "GitHub didn't report the uploaded zip's address and checksum; try again"
gh release edit "$tag" --repo "$repo" --draft=false

# A private release file can only be downloaded through its API address.
new=$(jq --arg url "$url" --arg sha "$sha" \
  '.plugins[0].source = {source: "archive", url: $url, sha256: $sha}' "$market")
printf '%s\n' "$new" > "$market"
if ! git diff --quiet -- "$market"; then
  git commit -qm "chore: point marketplace at $tag" -- "$market" || {
    git checkout -q HEAD -- "$market"
    fail "couldn't commit $market"
  }
fi
git_auth push origin main
echo "$tag is released"
