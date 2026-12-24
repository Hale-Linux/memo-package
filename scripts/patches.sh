#!/bin/bash
# patches.sh SRC   writes the changes in SRC (branch main, on top of patches/BASE) to patches/, and those
# to Memo's tests to patches/tests/: nobody needs them to build Memo, so a test that no longer fits
# cannot stop a release. Memo's documents are left out, because every new Memo changes them; those below
# internal/ are built into the program and stay.
# It fails while patches/ holds a file that is not one of the changes, and names it.
set -euo pipefail
shopt -s nullglob
src=${1:?patches.sh SRC}
cd "$(dirname "$0")/.."
read -r _ base <patches/BASE
tests=('*_test.go' '*/testdata/*' 'internal/e2e/*' 'internal/testdesk/*' 'frontend/test/*')
# These files are public: they name the project, not the person who made a change.
sender='Hale <hale-linux@users.noreply.github.com>'

# While a git am is stopped, main has only some of the changes and the others would look needless; while a
# rebase is, it still has the old ones.
for folder in rebase-merge rebase-apply; do
  if [[ -d $(git -C "$src" rev-parse --path-format=absolute --git-path $folder) ]]; then
    echo "patches.sh: $src has a rebase or git am that is not finished" >&2
    exit 1
  fi
done

new=$(mktemp -d)
trap 'rm -rf "$new"' EXIT
write() { # FOLDER PATHS...
  git -C "$src" format-patch -qN --zero-commit --no-signature -o "$new/$1" "$base..main" -- "${@:2}"
}
mapfile -t documents < <(git -C "$src" -c core.quotePath=false log --format= --name-only --no-renames \
  "$base..main" -- '*.md' ':(exclude)internal/' | sort -u)
write . "${tests[@]/#/:(exclude)}" "${documents[@]/#/:(exclude,literal)}"
write tests "${tests[@]}"
for patch in "$new"/{,tests/}*.patch; do
  # The head ends at the first empty line, and a long name goes on in a second one.
  awk -v sender="$sender" '
    body { print; next }
    /^From: / { print "From: " sender; long = 1; next }
    long && /^[ \t]/ { next }
    { print; long = 0; body = ($0 == "") }' "$patch" >"$patch.new"
  mv "$patch.new" "$patch"
done

# By their titles: who follows "remove it" below for a clone that has none of the changes loses them all.
titles() { for patch in "$1"/*.patch; do patch=${patch##*/}; echo "${patch#*-}"; done | sort; }
if [[ -n $(titles patches) && -z $(comm -12 <(titles patches) <(titles "$new")) ]]; then
  echo "patches.sh: main in $src has none of the changes in patches/, which stays as it is" >&2
  exit 1
fi
mkdir -p patches/tests
old=0
for patch in patches/{,tests/}*.patch; do
  if [[ ! -e $new/${patch#patches/} ]]; then
    echo "patches.sh: no longer one of the changes, remove it: $patch" >&2
    old=1
  fi
done
for patch in "$new"/{,tests/}*.patch; do cp "$patch" "patches/${patch#"$new"/}"; done
exit $old
