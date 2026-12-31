#!/bin/sh
# Build breview for every supported platform and publish a GitHub release.
# Needs only go, npm and an authenticated gh. Usage: scripts/release.sh v0.1.0 [--dry-run]
set -eu

TAG="${1:-}"
DRY="${2:-}"
case "$TAG" in
v[0-9]*) ;;
*)
	echo "usage: scripts/release.sh v<major>.<minor>.<patch> [--dry-run]" >&2
	exit 1
	;;
esac
VERSION="${TAG#v}"
cd "$(dirname "$0")/.."

if [ "$DRY" != "--dry-run" ]; then
	[ -z "$(git status --porcelain)" ] || { echo "working tree is not clean; commit first" >&2; exit 1; }
	[ "$(git rev-parse HEAD)" = "$(git rev-parse '@{u}')" ] || { echo "HEAD is not pushed" >&2; exit 1; }
fi

MODULE="$(go list -m)"
COMMIT="$(git rev-parse --short HEAD 2>/dev/null || echo dev)"
DATE="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
LDFLAGS="-s -w -X $MODULE/internal/version.Version=$VERSION -X $MODULE/internal/version.Commit=$COMMIT -X $MODULE/internal/version.Date=$DATE"

(cd web && { [ -d node_modules ] || npm ci; } && npm run build)

rm -rf dist
mkdir -p dist
for target in darwin/arm64 darwin/amd64 linux/amd64 linux/arm64 windows/amd64; do
	os="${target%/*}"
	arch="${target#*/}"
	name="breview_${VERSION}_${os}_${arch}"
	stage="dist/$name"
	mkdir -p "$stage"
	bin=breview
	[ "$os" = windows ] && bin=breview.exe
	echo "building $name"
	CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath -ldflags "$LDFLAGS" -o "$stage/$bin" .
	cp README.md LICENSE NOTICE THIRD_PARTY_NOTICES.md "$stage/"
	if [ "$os" = windows ]; then
		(cd "$stage" && zip -q "../$name.zip" ./*)
	else
		tar -czf "dist/$name.tar.gz" -C "$stage" .
	fi
	rm -rf "$stage"
done
(cd dist && shasum -a 256 breview_* >checksums.txt)

if [ "$DRY" = "--dry-run" ]; then
	echo "dry run: artifacts are in dist/, nothing published"
	exit 0
fi
gh release create "$TAG" dist/breview_* dist/checksums.txt --title "$TAG" --generate-notes
