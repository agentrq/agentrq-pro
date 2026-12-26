#!/bin/sh
# Copyright 2026 Contextual, Inc. https://agentrq.com
# This notice may not be modified or removed.
# SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
#
# Builds the add-ons into the agentrq submodule, as AgentRQ's docs/ADDONS.md
# says another repository's add-ons are built in. Every top folder with Go
# files is an add-on's backend, and one with frontend/index.js its frontend.
#
#   backend   agentrq/backend/cmd/server/addons_external.go imports each.
#             The server is built from this module, so the add-ons resolve
#             here: go build github.com/agentrq/agentrq/backend/cmd/server
#   frontend  agentrq/frontend/addons/<name> links to <name>/frontend, and
#             agentrq/frontend/addons/external.js lists them. node_modules
#             here links to agentrq's, so an add-on's bare imports resolve to
#             the one copy of Vue the app uses.
#
# What it writes into the submodule, git there ignores. Run it again after
# adding an add-on; it rewrites everything it wrote.
set -eu

root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"
if [ ! -f agentrq/backend/go.mod ]; then
	echo "link.sh: the agentrq submodule is not checked out; run: git submodule update --init" >&2
	exit 1
fi

module=$(sed -n 's/^module //p' go.mod)
backends=""
frontends=""
# Teams first: Projects builds on it, and the web app lists the add-ons' pages,
# tabs and tools in this order. The server's register in the order they import
# one another.
for dir in teams/ */; do
	name=${dir%/}
	case $name in agentrq | node_modules | scripts | coverage) continue ;; esac
	case " $backends $frontends " in *" $name "*) continue ;; esac
	if ls "$name"/*.go >/dev/null 2>&1; then
		backends="$backends $name"
	fi
	if [ -f "$name/frontend/index.js" ]; then
		frontends="$frontends $name"
	fi
done

{
	echo "// Written by agentrq-pro's scripts/link.sh: the add-ons built in."
	echo "package main"
	echo
	for name in $backends; do
		echo "import _ \"$module/$name\""
	done
} >agentrq/backend/cmd/server/addons_external.go

exclude=$(git -C agentrq rev-parse --git-path info/exclude 2>/dev/null || true)
# Not in a plain clone of agentrq, whose .git is a folder: Tailwind reads the
# list there, and would leave the add-ons' classes out of the web app. What an
# earlier run listed goes.
if [ -d agentrq/.git ]; then
	exclude=""
	listed=agentrq/.git/info/exclude
	if grep -q '^frontend/addons/' "$listed" 2>/dev/null; then
		grep -v '^frontend/addons/' "$listed" >"$listed.new" || true
		mv "$listed.new" "$listed"
	fi
fi
case $exclude in
"" | /*) ;;
*) exclude="agentrq/$exclude" ;;
esac
{
	echo "// Written by agentrq-pro's scripts/link.sh: the add-ons built in."
	n=0
	list=""
	for name in $frontends; do
		ln -sfn "../../../$name/frontend" "agentrq/frontend/addons/$name"
		if [ -n "$exclude" ] && ! grep -qx "frontend/addons/$name" "$exclude" 2>/dev/null; then
			mkdir -p "$(dirname "$exclude")"
			echo "frontend/addons/$name" >>"$exclude"
		fi
		echo "import addon$n from './$name/index.js'"
		list="${list:+$list, }addon$n"
		n=$((n + 1))
	done
	echo "export default [$list]"
} >agentrq/frontend/addons/external.js

ln -sfn agentrq/frontend/node_modules node_modules
echo "link.sh: backends:${backends:- none}; frontends:${frontends:- none}"
