#!/bin/bash
# patches.sh SRC   writes the changes in SRC (branch main, on top of patches/BASE) to patches/.
# It fails while patches/ holds a file that is not one of them, and names it.
set -euo pipefail
src=${1:?patches.sh SRC}
cd "$(dirname "$0")/.."
read -r _ base <patches/BASE
written=$(git -C "$src" format-patch -N --zero-commit --no-signature -o "$PWD/patches" "$base..main")
old=0
for patch in "$PWD"/patches/*.patch; do
  if ! grep -qxF "$patch" <<<"$written"; then
    echo "patches.sh: no longer one of the changes, remove it: patches/${patch##*/}" >&2
    old=1
  fi
done
exit $old
