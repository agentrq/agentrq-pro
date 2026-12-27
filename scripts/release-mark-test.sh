#!/bin/sh
# Copyright 2026 Contextual, Inc. https://agentrq.com
# This notice may not be modified or removed.
# SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

# release-mark.sh on a repository of its own, with a stand-in for gh that
# answers each commit with the file of its subject: "<base branch> <label>"
# lines, as release-mark.sh asks gh for them.
set -eu

script=$(cd "$(dirname "$0")" && pwd)/release-mark.sh
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir "$work/bin" "$work/labels" "$work/repo"
cat > "$work/bin/gh" <<'GH'
#!/bin/sh
commit=${2%/pulls}
file=$LABELS/$(git log -1 --format=%s "${commit##*/}")
[ -f "$file" ] && cat "$file" || { [ ! -f "$LABELS/broken" ] || exit 1; }
GH
chmod +x "$work/bin/gh"

cd "$work/repo"
git init -q
commit() {
  git -c user.name=t -c user.email=t@example.com commit -q --allow-empty -m "$1"
}
commit first
git tag v0.1.0
commit one
commit two

says() {
  got=$(PATH="$work/bin:$PATH" LABELS="$work/labels" GITHUB_REPOSITORY=o/r sh "$script" "$2" 2>/dev/null)
  [ "$got" = "$3" ] || { echo "release-mark-test: $1: said '$got', not '$3'" >&2; exit 1; }
}

# "two" is the commit released, "one" a pull request merged before it.
says "no labels" v0.1.0 ""
says "no release before" "" ""
printf 'main minor\nmain deploy:rolling\n' > "$work/labels/two"
says "rolling on the release pull request" v0.1.0 "Deploy: rolling"
rm "$work/labels/two"
echo "next deploy:rolling" > "$work/labels/one"
says "rolling on a feature pull request" v0.1.0 ""
echo "main deploy:rolling" > "$work/labels/one"
says "rolling on an earlier pull request into main" v0.1.0 ""
echo "next deploy:rolling" > "$work/labels/two"
says "rolling on the commit released, not into main" v0.1.0 ""
echo "main deploy:rolling" > "$work/labels/two"
echo "next deploy:by-hand" > "$work/labels/one"
says "by hand on a feature pull request wins" v0.1.0 "Deploy: by hand"
echo "main deploy:by-hand" > "$work/labels/two"
rm "$work/labels/one"
says "by hand on the release pull request" v0.1.0 "Deploy: by hand"
echo "main deploy:rolling" > "$work/labels/two"
echo "main deploy:by-hand" > "$work/labels/first"
says "the release before does not count" v0.1.0 "Deploy: rolling"
: > "$work/labels/broken"
says "labels that cannot be read" v0.1.0 "Deploy: by hand"

echo "release-mark-test: all passed"
