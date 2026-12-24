#!/bin/bash
# newer-memo.sh SRC GIT   puts the changes in SRC (branch main, on top of patches/BASE) on the
# newest commit of GIT's main branch and writes that commit to patches/BASE. A change that no
# longer fits stops it: solve it in SRC, `git rebase --continue`, and run this again.
set -euo pipefail
src=${1:?newer-memo.sh SRC GIT} git=${2:?newer-memo.sh SRC GIT}
cd "$(dirname "$0")/.."

if [[ -n $(git -C "$src" status --porcelain) ]]; then
  echo "newer-memo.sh: $src has changes that are not committed, or a rebase that is not finished" >&2
  exit 1
fi
git -C "$src" fetch -q --tags "$git" main
new=$(git -C "$src" rev-parse FETCH_HEAD)
# Where the changes begin: a rebase that was finished by hand has moved them already.
read -r _ base <patches/BASE
if git -C "$src" merge-base --is-ancestor "$new" main; then base=$new; fi
git -C "$src" rebase -q --onto "$new" "$base" main
echo "$(git -C "$src" describe --tags "$new") $new" >patches/BASE
echo "Memo $(cat patches/BASE)"
