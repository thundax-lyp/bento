#!/bin/sh
set -eu

cd "$(dirname "$0")/.."
unformatted=$(gofmt -l apps/bento-server)
if [ -n "$unformatted" ]; then
    printf 'Go files need formatting:\n%s\n' "$unformatted" >&2
    exit 1
fi

go -C apps/bento-server vet ./...
go -C apps/bento-server test ./...
test "$(go -C apps/bento-server run .)" = Bento
