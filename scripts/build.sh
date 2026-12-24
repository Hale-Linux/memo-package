#!/bin/bash
# build.sh SRC GIT   builds Memo's program and window into build/. SRC is a folder with the
# patches applied; without it Memo is fetched from GIT as patches/BASE says and patched.
set -euo pipefail
cd "$(dirname "$0")/.."
package=$PWD src=${1:-} git=${2:-}

mkdir -p build
if [[ -z $src ]]; then
  read -r tag commit <patches/BASE
  # Named after the patches: changed ones are never overlooked, and what broke off has another name.
  src=$package/build/memo-$tag-$(cat patches/BASE patches/*.patch | sha256sum | cut -c1-12)
  if [[ ! -d $src ]]; then
    new=$(mktemp -d "$package/build/unfinished.XXXXXX")
    # By its name, which nothing can move: a commit between two versions has no tag.
    git -C "$new" init -q
    git -C "$new" fetch -q --depth 1 "$git" "$commit"
    git -C "$new" -c advice.detachedHead=false checkout -q FETCH_HEAD
    git -C "$new" -c user.name=Hale -c user.email=build@localhost -c commit.gpgsign=false am -q "$package"/patches/*.patch
    mv "$new" "$src"
  fi
fi
src=$(cd "$src" && pwd)

echo "Memo: the program"
(cd "$src" && CGO_ENABLED=1 "$GO" build -tags sqlite_fts5 -trimpath -buildvcs=false -ldflags '-s -w' -o "$package/build/memo-backend" .)

(cd "$src" && CGO_ENABLED=0 "$GO" build -trimpath -buildvcs=false -ldflags '-s -w' -o "$package/build/medium-setup" ./cmd/system-setup)
# Two builds of the same Memo have to be told apart: the later one is the newer one.
echo "$(tr -d ' \nvV' <"$src/version").$(date -u -d "@${SOURCE_DATE_EPOCH:-$(date +%s)}" +%Y%m%d%H%M)" >build/version
(cd updater && CGO_ENABLED=0 "$GO" build -trimpath -buildvcs=false -ldflags "-s -w -X main.source=${MEMO_UPDATES:-}" -o ../build/hale-memo-update ./cmd/hale-memo-update)

echo "Memo: the window"
(cd "$src/frontend" && "$FLUTTER" pub get --enforce-lockfile && MEMO_WITHOUT_TRAY=1 "$FLUTTER" build linux --release --no-pub)
echo "Memo: the program for subscriptions"
case $(uname -m) in
  x86_64) proxy=linux/cliproxy window=x64 ;;
  aarch64) proxy=linux/cliproxy-arm64 window=arm64 ;;
  *) echo "build.sh: no CLIProxyAPI for $(uname -m)" >&2; exit 1 ;;
esac
# Fetched and compared with the checksum in Memo's sources (internal/cliproxy/PINNED.txt).
"$src/scripts/vendor_cliproxy.sh" "$package/build/binaries" "$proxy"

ln -sfn "$src/frontend/build/linux/$window/release/bundle" build/window
install -m644 "$src/LICENSE" build/LICENSE
