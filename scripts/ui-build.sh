#!/bin/sh
# Build the module's browser half on this machine, with no container.
#
#   sh scripts/setup.sh      once: fetches the Prusa Connect source into .core
#   sh scripts/ui-build.sh
#
# Needs Go, and Node 22 or newer with corepack (pnpm comes through it). What it
# does:
#   1. regenerates client/ (the typed client for the module's routes) from
#      openapi.json, under the namespace its go.mod gives it
#   2. runs scripts/ui-steps.sh: builds the two library packages from .core, the
#      client and the bundle (formatting ui/ with prettier, then lint, type
#      check, tests and build)
#   3. leaves the release's browser half in ui/dist: module.yaml and ui/
set -eu

HERE=$(cd "$(dirname "$0")/.." && pwd)

need() {
	command -v "$1" > /dev/null 2>&1 || {
		echo "FAIL  $1 is not installed. $2" >&2
		exit 1
	}
}
need go "Install Go, the version in go.mod or newer."
need node "Install Node 22 or newer."
need corepack "It comes with Node; install a Node that has it, or run: npm install -g corepack"

[ "$(node -p 'process.versions.node.split(".")[0]')" -ge 22 ] ||
	{ echo "FAIL  Node $(node --version) is too old: 22 or newer is needed" >&2; exit 1; }
[ -d "$HERE/.core/sdk" ] || { echo "FAIL  no .core: run  sh scripts/setup.sh  first" >&2; exit 1; }

# github.com/<owner>/<name> is the namespace com.github.aux.<owner>.<name>: the
# one the host derives, and the one the typed client's routes are under.
MODULE=$(sh "$HERE/scripts/manifest-field.sh" module)
case $MODULE in
github.com/*/*) ;;
*) echo "FAIL  go.mod's module path is not github.com/<owner>/<name>: $MODULE" >&2; exit 1 ;;
esac
NAMESPACE=com.github.aux.$(printf '%s' "$MODULE" | cut -d/ -f2).$(printf '%s' "$MODULE" | cut -d/ -f3)
NAME=$(sh "$HERE/scripts/manifest-field.sh" name)

echo "1. generating the typed client for $NAMESPACE..."
(cd "$HERE/.core" && go run ./cmd/generate-client-sdk -module -namespace "$NAMESPACE" \
	-name "$NAME-client" -document "$HERE/openapi.json" -out "$HERE/client" > /dev/null)

echo "2. building the browser half (the first run downloads packages, and takes a few minutes)..."
CI=true FORMAT=1 sh "$HERE/scripts/ui-steps.sh"

echo "3. the browser half is in ui/dist:"
find "$HERE/ui/dist" -type f | sed "s#$HERE/##" | sort
