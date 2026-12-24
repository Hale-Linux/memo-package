#!/bin/bash
# newer-memo.sh SRC GIT   puts the changes in SRC (branch main, on top of patches/BASE) on the newest
# Memo and writes that one to patches/BASE. The newest is the newest tag like v1.2.3 in GIT, as for a
# release of Hale (release/newest.sh in the image). A change that no longer fits stops it: solve it in
# SRC, `git rebase --continue`, and run this again.
set -euo pipefail
src=${1:?newer-memo.sh SRC GIT} git=${2:?newer-memo.sh SRC GIT}
cd "$(dirname "$0")/.."

open=$(git -C "$src" status --porcelain)
for folder in rebase-merge rebase-apply; do # the second one is that of git am
  if [[ -d $(git -C "$src" rev-parse --path-format=absolute --git-path $folder) ]]; then open=$folder; fi
done
if [[ -n $open ]]; then
  echo "newer-memo.sh: $src has changes that are not committed, or a rebase or git am that is not finished" >&2
  exit 1
fi
tag=$(git ls-remote --tags --refs "$git" | sed -nE 's#.*\trefs/tags/(v[0-9]+\.[0-9]+\.[0-9]+)$#\1#p' | sort -V | tail -1)
if [[ -z $tag ]]; then
  echo "newer-memo.sh: no tag like v1.2.3 in $git" >&2
  exit 1
fi
git -C "$src" fetch -q --tags "$git" main
memo=$(git -C "$src" rev-parse FETCH_HEAD)
new=$(git -C "$src" rev-parse "$tag^{commit}")
read -r _ said <patches/BASE
# Where the changes begin: above the newest of Memo's own commits in main. patches/BASE does not know a
# rebase that was finished by hand; what lies above it would then be Memo's as well.
base=$(git -C "$src" merge-base main "$new" "$memo" "$said" || true)
if [[ -z $base || $base == "$(git -C "$src" rev-parse main)" ]]; then
  cat >&2 <<EOT
newer-memo.sh: main in $src does not have the changes. Put them on it and run this again:
  git -C '$src' checkout -B main $said
  git -C '$src' am --3way '$PWD'/patches/*.patch '$PWD'/patches/tests/*.patch
EOT
  exit 1
fi
if git -C "$src" merge-base --is-ancestor "$new" "$base"; then
  new=$base # They stand there already, or on a commit that has no tag yet.
else
  git -C "$src" rebase -q --onto "$new" "$base" main
fi
echo "$(git -C "$src" describe --tags "$new") $new" >patches/BASE
echo "Memo $(cat patches/BASE)"
