#!/bin/bash

# Releases the version in cmd/version.go. Run it with make release once the release changes are on master.
#
# CHANGELOG.md's newest entry must be for that version, so the tag, cmd/version.go, and CHANGELOG.md
# always agree. If the entry is still marked unreleased, the script dates it today, commits that, and
# pushes it to master. It then saves the entry as a draft GitHub release titled with the tag, and creates
# and pushes the tag, which starts the goreleaser workflow. The workflow uploads the binaries to the draft
# and publishes it last, because immutable releases cannot be changed once published. To write different
# notes, save a draft titled with the tag (for example v1.2.3) before running it, and that draft is used.

set -euo pipefail

REMOTE=origin
BRANCH=master

fail() {
    echo "release: $*" >&2
    exit 1
}

command -v gh >/dev/null || fail "the GitHub CLI (gh) is required"

# gh's login may be a fine-grained token for an organization, which cannot reach this repo, because
# a fine-grained token covers a single owner. So use a token saved for releases in the macOS keychain
# when there is one, unless a token is already set. Save one with Contents: Read and write on this repo:
#   security add-generic-password -a "$USER" -s ghorg-release-token -w
KEYCHAIN_SERVICE=ghorg-release-token
if [ -z "${GH_TOKEN:-}${GITHUB_TOKEN:-}" ] && command -v security >/dev/null &&
    keychain_token=$(security find-generic-password -s "$KEYCHAIN_SERVICE" -w 2>/dev/null) &&
    [ -n "$keychain_token" ]; then
    export GH_TOKEN="$keychain_token"
    echo "Using the GitHub token from the $KEYCHAIN_SERVICE keychain item"
fi
unset keychain_token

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

# The newest CHANGELOG.md entry must be the version being released.
latest_heading=$(grep -m1 -E '^## \[' CHANGELOG.md || true)
[ -n "$latest_heading" ] || fail "CHANGELOG.md has no version entries"
latest_version=$(sed -E 's/^## \[([^]]*)\].*/\1/' <<<"$latest_heading")
[ "$latest_version" = "${version#v}" ] ||
    fail "CHANGELOG.md's newest entry is $latest_version, but cmd/version.go is $version. Make them match first"

release_date=""
case "$latest_heading" in
    *[Uu]nreleased*) release_date=$(date +%-m/%-d/%y) ;;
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

work_dir=$(mktemp -d)
trap 'rm -rf "$work_dir"' EXIT
notes_file="$work_dir/notes.md"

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
else
    echo "The existing draft release titled $version has the release notes."
fi

echo
echo "This will:"
if [ -n "$release_date" ]; then
    echo "  - Date the CHANGELOG.md entry $release_date, commit it, and push it to $BRANCH"
fi
if [ "$create_draft" = true ]; then
    echo "  - Create the $version draft release with these notes"
fi
echo "  - Create and push tag $version"
read -r -p "Continue? [y/N] " answer
case "$answer" in
    y | Y | yes) ;;
    *) fail "aborted" ;;
esac

if [ -n "$release_date" ]; then
    awk -v h="$changelog_heading" -v d="$release_date" '
        !done && index($0, h) == 1 { sub(/ - [Uu]nreleased[[:space:]]*$/, " - " d); done = 1 }
        { print }
    ' CHANGELOG.md >"$work_dir/CHANGELOG.md"
    cat "$work_dir/CHANGELOG.md" >CHANGELOG.md
    grep -qxF "$changelog_heading - $release_date" CHANGELOG.md ||
        fail "could not date the entry. Expected its heading to end in ' - unreleased'. Date it by hand, push that, then run make release again"
    git commit --quiet -m "Release $version" -- CHANGELOG.md ||
        fail "could not commit the dated CHANGELOG.md. Commit and push it yourself, then run make release again"
    git push "$REMOTE" "HEAD:$BRANCH" ||
        fail "could not push the dated CHANGELOG.md to $REMOTE/$BRANCH. It is committed locally, so push it yourself, then run make release again"
    commit=$(git rev-parse HEAD)
fi

if [ "$create_draft" = true ]; then
    gh release create "$version" --draft --title "$version" --target "$commit" --notes-file "$notes_file" ||
        fail "could not create the draft release. gh's github.com token needs Contents: Read and write on this repo (fine-grained token) or the repo scope (classic token). Nothing was tagged, so run make release again after fixing it"
fi

git tag "$version" "$commit"
if ! git push "$REMOTE" "refs/tags/$version"; then
    git tag -d "$version" >/dev/null
    fail "could not push $version, so the local tag was removed. Run make release again to retry with the same draft"
fi

echo "Pushed $version. Follow the release at $repo_url/actions/workflows/goreleaser.yml"
