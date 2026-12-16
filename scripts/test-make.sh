#!/bin/sh
# Substitute echo for the binary and skip the build. Never contact a live hub.
set -eu
make_cmd=$1
check() {
    expected=$1
    shift
    actual=$("$make_cmd" --no-print-directory -s -o build HUB=echo "$@")
    if [ "$actual" != "$expected" ]; then
        echo "make $* produced '$actual', expected '$expected'" >&2
        exit 1
    fi
}

check 'unpark --all' unpark
check 'unpark --all' unpark ARGS=--all
check 'unpark --all --force' unpark 'ARGS=--all --force'
check 'unpark --id orbit.dev --force' unpark 'ARGS=--id orbit.dev --force'
check 'unpark orbit.dev' unpark WHO=orbit.dev
check 'unpark --project orbit --id dev' unpark 'ARGS=--project orbit --id dev'
check 'unpark --all --reason done' unpark 'ARGS=--all --reason done'
check 'parking --all' parking ALL=1
check 'parking --all' parking ARGS=--all
check 'chat list --for orbit' chats FOR=orbit
check 'chat list --for orbit' chats 'ARGS=--for orbit'
check 'skill install --project orbit --agent all' skill-install PROJECT=orbit AGENT=all
check 'skill install --dir sample' skill-install 'ARGS=--dir sample'
check 'check --env test' doctor 'ARGS=--env test'
check 'projects --help' projects ARGS=--help
check 'secret list --help' secrets ARGS=--help
check 'skill show --help' skill ARGS=--help
