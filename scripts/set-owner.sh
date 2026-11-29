#!/bin/sh
# Put your GitHub user or organization name where this module has a placeholder.
#
#   sh scripts/set-owner.sh <github-owner>
#
# The owner is part of the module's identity: the Go module path, the fault
# domain, the namespace Prusa Connect derives from the repository address
# (com.github.aux.<owner>.ntfy-notifications), which the settings page looks its
# own instance up by, and the manifest's codeowner. They have to agree, and a
# test (TestTheModulesIdentityAgreesEverywhere) fails when they do not.
#
# Run it once, before the first build, then `sh scripts/ui-build.sh`, which
# regenerates the typed client under the new namespace.
set -eu

HERE=$(cd "$(dirname "$0")/.." && pwd)
OLD=yourname
NEW=${1:-}

case "$NEW" in
'' | *[!a-z0-9-]* | -* | *-)
	echo "usage: sh scripts/set-owner.sh <github-owner>" >&2
	echo "       lowercase letters, digits and hyphens, not starting or ending with a hyphen" >&2
	exit 2
	;;
esac

if [ "$NEW" = "$OLD" ]; then
	echo "nothing to do: the owner is already $OLD"
	exit 0
fi

# Every text file of the tree that is ours: not dependencies, build output, or
# the checkout of Prusa Connect in .core.
FILES=$(grep -rIl "$OLD" "$HERE" \
	--exclude-dir=node_modules --exclude-dir=dist --exclude-dir=.core --exclude-dir=.git \
	--exclude-dir=dist-bundles --exclude=pnpm-lock.yaml --exclude=set-owner.sh || true)

for file in $FILES; do
	# Not sed -i: its flag differs between GNU and BSD, and this runs on both.
	tmp=$(mktemp)
	sed "s/$OLD/$NEW/g" "$file" > "$tmp"
	cat "$tmp" > "$file"
	rm -f "$tmp"
done

echo "owner is now $NEW in:"
for file in $FILES; do echo "  ${file#"$HERE"/}"; done
echo "the namespace is com.github.aux.$NEW.ntfy-notifications"
echo "next: sh scripts/ui-build.sh   (regenerates the typed client)"
