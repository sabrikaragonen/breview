#!/bin/sh
# Tests for install.sh's platform detection, checksum verification and install flow.
# Uses BREVIEW_DIST_DIR with a fake release, so it needs neither gh nor network.
set -eu
cd "$(dirname "$0")"
BREVIEW_INSTALL_SOURCED=1
export BREVIEW_INSTALL_SOURCED
# shellcheck disable=SC1091
. ./install.sh

fails=0
check() { # check <name> <want> <got>
	if [ "$2" = "$3" ]; then echo "ok   $1"; else echo "FAIL $1: want '$2', got '$3'"; fails=$((fails + 1)); fi
}
plat() { (BREVIEW_UNAME_S="$1" BREVIEW_UNAME_M="$2" detect_platform 2>&1) || true; }

check "darwin arm64" "darwin arm64" "$(plat Darwin arm64)"
check "darwin x86_64" "darwin amd64" "$(plat Darwin x86_64)"
check "linux aarch64" "linux arm64" "$(plat Linux aarch64)"
check "linux amd64" "linux amd64" "$(plat Linux amd64)"
case "$(plat FreeBSD amd64)" in *"unsupported OS"*) check "freebsd rejected" 1 1 ;; *) check "freebsd rejected" 1 0 ;; esac
case "$(plat Linux riscv64)" in *"unsupported architecture"*) check "riscv rejected" 1 1 ;; *) check "riscv rejected" 1 0 ;; esac

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
mkdir "$tmp/src" "$tmp/dist"
printf '#!/bin/sh\necho "breview fake"\n' >"$tmp/src/breview"
chmod +x "$tmp/src/breview"
a="breview_1.0.0_linux_amd64.tar.gz"
tar -czf "$tmp/dist/$a" -C "$tmp/src" breview
printf '%s  %s\n' "$(sha256_of "$tmp/dist/$a")" "$a" >"$tmp/dist/checksums.txt"

# shellcheck disable=SC2034
out="$( (verify_checksum "$tmp/dist" "$a") 2>&1 && echo verified)"
check "checksum accepted" "verified" "$out"

printf 'x' >>"$tmp/dist/$a"
case "$( (verify_checksum "$tmp/dist" "$a") 2>&1 || true)" in *"checksum mismatch"*) check "tampered archive rejected" 1 1 ;; *) check "tampered archive rejected" 1 0 ;; esac
case "$( (verify_checksum "$tmp/dist" "other.tar.gz") 2>&1 || true)" in *"not listed"*) check "unlisted archive rejected" 1 1 ;; *) check "unlisted archive rejected" 1 0 ;; esac

# end to end through main()
tar -czf "$tmp/dist/$a" -C "$tmp/src" breview
printf '%s  %s\n' "$(sha256_of "$tmp/dist/$a")" "$a" >"$tmp/dist/checksums.txt"
(BREVIEW_UNAME_S=Linux BREVIEW_UNAME_M=x86_64 BREVIEW_DIST_DIR="$tmp/dist" BREVIEW_INSTALL_DIR="$tmp/bin" main >"$tmp/out" 2>&1) || true
check "installed binary exists" "yes" "$([ -x "$tmp/bin/breview" ] && echo yes || echo no)"
check "path hint printed" "yes" "$(grep -q 'export PATH=' "$tmp/out" && echo yes || echo no)"

[ "$fails" -eq 0 ] || { echo "$fails failure(s)"; exit 1; }
echo "all install.sh tests passed"
