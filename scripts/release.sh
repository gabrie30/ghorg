#!/bin/bash

# Releases the version in cmd/version.go. Run it with make release once the release changes
# are on master and CHANGELOG.md has a dated entry for the new version.
#
# It saves that CHANGELOG.md entry as a draft GitHub release titled with the tag, then creates
# and pushes the tag, which starts the goreleaser workflow. The workflow uploads the binaries to
# the draft and publishes it last, because immutable releases cannot be changed once published.
# To write different notes, save a draft titled with the tag (for example v1.2.3) before running
# it, and that draft is used instead.

set -euo pipefail

REMOTE=origin
BRANCH=master

fail() {
    echo "release: $*" >&2
    exit 1
}

command -v gh >/dev/null || fail "the GitHub CLI (gh) is required"

version=$(sed -nE 's/^const ghorgVersion = "(v[0-9]+\.[0-9]+\.[0-9]+)"$/\1/p' cmd/version.go)
[ -n "$version" ] || fail "could not read ghorgVersion from cmd/version.go"
changelog_heading="## [${version#v}]"

current_branch=$(git rev-parse --abbrev-ref HEAD)
[ "$current_branch" = "$BRANCH" ] || fail "releases are tagged from $BRANCH, but you are on $current_branch"

[ -z "$(git status --porcelain)" ] || fail "the working tree has uncommitted changes. Commit or stash them first"

git fetch --quiet --tags "$REMOTE" "$BRANCH"
[ "$(git rev-parse HEAD)" = "$(git rev-parse "$REMOTE/$BRANCH")" ] ||
    fail "local $BRANCH does not match $REMOTE/$BRANCH. Push or pull first"
commit=$(git rev-parse HEAD)

if git rev-parse -q --verify "refs/tags/$version" >/dev/null ||
    [ -n "$(git ls-remote --tags "$REMOTE" "refs/tags/$version")" ]; then
    fail "tag $version already exists. Bump ghorgVersion in cmd/version.go first"
fi

heading_line=$(awk -v h="$changelog_heading" 'index($0, h) == 1 { print; exit }' CHANGELOG.md)
[ -n "$heading_line" ] || fail "CHANGELOG.md has no entry for ${version#v}"
case "$heading_line" in
    *unreleased*) fail "CHANGELOG.md still marks ${version#v} as unreleased. Set the release date first" ;;
esac

repo_url=$(gh api "repos/{owner}/{repo}" --jq .html_url)

# GoReleaser finds the draft by its title, so the title must match the tag exactly.
drafts=$(gh api --paginate "repos/{owner}/{repo}/releases?per_page=100" \
    --jq ".[] | select(.draft and .name == \"$version\") | .id" | wc -l | tr -d ' ')
case "$drafts" in
    0) create_draft=true ;;
    1) create_draft=false ;;
    *) fail "found $drafts draft releases titled $version. Delete the extras so GoReleaser uses the right one" ;;
esac

notes_file=$(mktemp)
trap 'rm -f "$notes_file"' EXIT

echo "Releasing $version from $BRANCH at $(git log -1 --format='%h %s')"
if [ "$create_draft" = true ]; then
    # The entry's lines up to the next version heading, without leading or trailing blank lines.
    awk -v h="$changelog_heading" '
        index($0, h) == 1 { found = 1; next }
        found && /^## \[/ { exit }
        found { lines[++n] = $0; if ($0 ~ /[^[:space:]]/) { if (!first) first = n; last = n } }
        END { if (first) for (i = first; i <= last; i++) print lines[i] }
    ' CHANGELOG.md >"$notes_file"
    [ -s "$notes_file" ] || fail "the CHANGELOG.md entry for ${version#v} is empty"

    echo
    echo "Release notes from CHANGELOG.md:"
    echo
    sed 's/^/    /' "$notes_file"
    echo
    prompt="Create the $version draft release with these notes and push tag $version? [y/N] "
else
    echo "Using the existing draft release titled $version for the release notes."
    prompt="Push tag $version? [y/N] "
fi

read -r -p "$prompt" answer
case "$answer" in
    y | Y | yes) ;;
    *) fail "aborted" ;;
esac

if [ "$create_draft" = true ]; then
    gh release create "$version" --draft --title "$version" --target "$commit" --notes-file "$notes_file" ||
        fail "could not create the draft release. gh's github.com token needs Contents: Read and write on this repo (fine-grained token) or the repo scope (classic token). Nothing was tagged, so run make release again after fixing it"
fi

git tag "$version"
if ! git push "$REMOTE" "refs/tags/$version"; then
    git tag -d "$version" >/dev/null
    fail "could not push $version, so the local tag was removed. Run make release again to retry with the same draft"
fi

echo "Pushed $version. Follow the release at $repo_url/actions/workflows/goreleaser.yml"
