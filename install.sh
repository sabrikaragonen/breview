#!/bin/sh
# Install breview from its GitHub release.
#
#   curl -fsSL https://raw.githubusercontent.com/sabrikaragonen/breview/main/install.sh | sh
#   ./install.sh            # latest release
#   ./install.sh v0.2.0     # a specific tag
#
# Environment:
#   BREVIEW_INSTALL_DIR  where to put the binary (default: ~/.local/bin)
#   BREVIEW_DIST_DIR     install from a local dist/ directory instead of
#                        downloading (testing)
set -eu

REPO="sabrikaragonen/breview"

say() { printf '%s\n' "$*"; }
die() { printf 'install.sh: %s\n' "$*" >&2; exit 1; }

# detect_platform prints "<os> <arch>" as release archives are named.
# BREVIEW_UNAME_S / BREVIEW_UNAME_M override uname (for tests).
detect_platform() {
	s="${BREVIEW_UNAME_S:-$(uname -s)}"
	m="${BREVIEW_UNAME_M:-$(uname -m)}"
	case "$s" in
		Darwin) os=darwin ;;
		Linux) os=linux ;;
		*) die "unsupported OS: $s (Windows: download the .zip from the release page)" ;;
	esac
	case "$m" in
		x86_64 | amd64) arch=amd64 ;;
		arm64 | aarch64) arch=arm64 ;;
		*) die "unsupported architecture: $m" ;;
	esac
	printf '%s %s\n' "$os" "$arch"
}

sha256_of() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum "$1" | cut -d ' ' -f 1
	elif command -v shasum >/dev/null 2>&1; then
		shasum -a 256 "$1" | cut -d ' ' -f 1
	else
		die "need sha256sum or shasum to verify the download"
	fi
}

# verify_checksum <dir> <archive-name>: checks <dir>/<archive-name> against <dir>/checksums.txt.
verify_checksum() {
	dir="$1"
	name="$2"
	want="$(awk -v n="$name" '$2 == n || $2 == "*" n { print $1; exit }' "$dir/checksums.txt")"
	[ -n "$want" ] || die "$name is not listed in checksums.txt"
	got="$(sha256_of "$dir/$name")"
	[ "$want" = "$got" ] || die "checksum mismatch for $name (expected $want, got $got)"
}

# download <dir> <os> <arch> <tag-or-empty>: places the archive and checksums.txt in <dir>.
download() {
	dir="$1"
	os="$2"
	arch="$3"
	tag="${4:-}"
	if [ -n "${BREVIEW_DIST_DIR:-}" ]; then
		cp "$BREVIEW_DIST_DIR"/breview_*_"${os}_${arch}".tar.gz "$BREVIEW_DIST_DIR/checksums.txt" "$dir/" ||
			die "no breview_*_${os}_${arch}.tar.gz and checksums.txt in $BREVIEW_DIST_DIR"
		return
	fi
	# Public repository: plain HTTPS, no GitHub login needed.
	if command -v curl >/dev/null 2>&1; then
		[ -n "$tag" ] || tag="$(latest_tag)"
		if [ -n "$tag" ]; then
			base="https://github.com/$REPO/releases/download/$tag"
			name="breview_${tag#v}_${os}_${arch}.tar.gz"
			if curl -fsSL -o "$dir/$name" "$base/$name" && curl -fsSL -o "$dir/checksums.txt" "$base/checksums.txt"; then
				return
			fi
			rm -f "$dir/$name" "$dir/checksums.txt"
		fi
	fi
	# Private repository (or no curl): go through the gh CLI and the user's login.
	command -v gh >/dev/null 2>&1 || die "could not download the release over HTTPS; if the repository is private install the GitHub CLI (https://cli.github.com) and run: gh auth login"
	gh auth status >/dev/null 2>&1 || die "gh is not authenticated: run: gh auth login"
	# shellcheck disable=SC2086
	gh release download $tag --repo "$REPO" --dir "$dir" \
		--pattern "breview_*_${os}_${arch}.tar.gz" --pattern checksums.txt ||
		die "could not download the release from $REPO (do you have access to the repository?)"
}

# latest_tag prints the tag of the latest release, or nothing when it cannot be read anonymously.
latest_tag() {
	url="$(curl -fsSL -o /dev/null -w '%{url_effective}' "https://github.com/$REPO/releases/latest" 2>/dev/null)" || return 0
	case "$url" in
	*/releases/tag/*) printf '%s\n' "${url##*/}" ;;
	esac
}

main() {
	tag="${1:-}"
	set -- $(detect_platform)
	os="$1"
	arch="$2"
	tmp="$(mktemp -d)"
	trap 'rm -rf "$tmp"' EXIT

	say "Installing breview for ${os}/${arch} from ${BREVIEW_DIST_DIR:-$REPO}..."
	download "$tmp" "$os" "$arch" "$tag"

	archive="$(cd "$tmp" && ls breview_*_"${os}_${arch}".tar.gz | head -n 1)"
	[ -n "$archive" ] || die "archive not found after download"
	verify_checksum "$tmp" "$archive"
	say "Checksum OK ($archive)"

	tar -xzf "$tmp/$archive" -C "$tmp" breview || die "breview binary not found in $archive"
	dest="${BREVIEW_INSTALL_DIR:-$HOME/.local/bin}"
	mkdir -p "$dest"
	install -m 0755 "$tmp/breview" "$dest/breview"
	say "Installed $dest/breview"

	case ":$PATH:" in
		*":$dest:"*) ;;
		*) say "Add it to your PATH:  export PATH=\"$dest:\$PATH\"" ;;
	esac
	"$dest/breview" --version || true
}

# Sourcing the file (BREVIEW_INSTALL_SOURCED=1) exposes the functions for tests.
if [ "${BREVIEW_INSTALL_SOURCED:-}" != 1 ]; then
	main "$@"
fi
