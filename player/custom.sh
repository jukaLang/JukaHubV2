#!/bin/sh
# NX Redux custom entry point for JukaHub.
# Some NX Redux app menus look for custom.sh instead of launch.sh.
cd "$(dirname "$0")" || exit 1
exec ./launch-nx.sh "$@"
