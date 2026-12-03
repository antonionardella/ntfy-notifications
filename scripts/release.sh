#!/bin/sh
# Create the GitHub release that publishes this version, from the commit that has it.
#
#   sh scripts/release.sh             create the release
#   sh scripts/release.sh --dry-run   check everything, and print what it would run
#
# The marketplace reads the version from module.yaml in the commit the release's
# tag points at. A release created before the version bump was committed and
# pushed is tagged on the commit without it, and publishes the old version again.
# So this refuses to run until the version is the same in module.yaml and main.go,
# CHANGELOG.md has its section, the working tree is clean, the commit is pushed,
# and the tag is not taken; and it pins the release to that exact commit.
set -eu

HERE=$(cd "$(dirname "$0")/.." && pwd)
cd "$HERE"

DRY=0
case "${1:-}" in
'') ;;
--dry-run) DRY=1 ;;
*) echo "usage: sh scripts/release.sh [--dry-run]" >&2; exit 2 ;;
esac

fail() {
	echo "FAIL  $1" >&2
	exit 1
}

VERSION=$(sh scripts/manifest-field.sh version | tr -d '"[:space:]')
BINARY=$(sed -n 's/.*extension\.Version("\([^"]*\)").*/\1/p' main.go | head -n 1)
TAG=v$VERSION

[ "$BINARY" = "$VERSION" ] ||
	fail "main.go reports version '$BINARY' and module.yaml declares '$VERSION': make them the same"

grep -qF "## $VERSION" CHANGELOG.md ||
	fail "CHANGELOG.md has no '## $VERSION' section: the release notes are made from it"

command -v git > /dev/null 2>&1 || fail "git is not installed"
git rev-parse --git-dir > /dev/null 2>&1 || fail "this is not a git repository"

[ -z "$(git status --porcelain)" ] ||
	fail "there are uncommitted changes. Commit them first (the version bump is one), so the release has them: git status"

UPSTREAM=$(git rev-parse --abbrev-ref '@{upstream}' 2> /dev/null) ||
	fail "this branch has no upstream. Push it first: git push -u origin HEAD"
[ "$(git rev-parse HEAD)" = "$(git rev-parse '@{upstream}')" ] ||
	fail "this commit is not pushed to $UPSTREAM. Push it first: git push"

REMOTE=${UPSTREAM%%/*}
if [ -n "$(git ls-remote --tags "$REMOTE" "refs/tags/$TAG" 2> /dev/null)" ] || git rev-parse -q --verify "refs/tags/$TAG" > /dev/null; then
	fail "the tag $TAG already exists. The marketplace has seen that version (a rejected one counts): raise 'version' in module.yaml and main.go, add it to CHANGELOG.md, commit and push"
fi

# The notes are the version's section of the changelog.
NOTES=$(mktemp)
trap 'rm -f "$NOTES"' EXIT
awk -v want="## $VERSION" '
	index($0, "## ") == 1 { if (found) exit; found = index($0, want) == 1; next }
	found { print }
' CHANGELOG.md | sed '1{/^$/d}' > "$NOTES"
[ -s "$NOTES" ] || fail "the '## $VERSION' section of CHANGELOG.md is empty"

PRE=
case $VERSION in *-*) PRE=--prerelease ;; esac

COMMIT=$(git rev-parse HEAD)
echo "version $VERSION, tag $TAG, commit $(git rev-parse --short HEAD) (pushed to $UPSTREAM)"

if [ "$DRY" = 1 ]; then
	echo "would run: gh release create $TAG --title $VERSION --target $COMMIT --notes-file <changelog section> $PRE"
	echo "--- notes ---"
	cat "$NOTES"
	exit 0
fi

command -v gh > /dev/null 2>&1 || fail "the GitHub CLI (gh) is not installed"

# shellcheck disable=SC2086 # $PRE is empty or one flag.
gh release create "$TAG" --title "$VERSION" --target "$COMMIT" --notes-file "$NOTES" $PRE
