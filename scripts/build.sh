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
    git -c advice.detachedHead=false clone -q --depth 1 --branch "$tag" "$git" "$new"
    if [[ $(git -C "$new" rev-parse HEAD) != "$commit" ]]; then
      echo "build.sh: $tag is not the commit the patches were made for" >&2
      exit 1
    fi
    git -C "$new" -c user.name=Hale -c user.email=build@localhost -c commit.gpgsign=false am -q "$package"/patches/*.patch
    mv "$new" "$src"
  fi
fi
src=$(cd "$src" && pwd)

echo "Memo: the program"
(cd "$src" && CGO_ENABLED=1 "$GO" build -tags sqlite_fts5 -trimpath -buildvcs=false -ldflags '-s -w' -o "$package/build/memo-backend" .)

echo "Memo: the window"
(cd "$src/frontend" && "$FLUTTER" pub get --enforce-lockfile && MEMO_WITHOUT_TRAY=1 "$FLUTTER" build linux --release --no-pub)
ln -sfn "$src/frontend/build/linux/x64/release/bundle" build/window
install -m644 "$src/LICENSE" build/LICENSE
