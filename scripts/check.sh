#!/bin/sh
set -eu

cd "$(dirname "$0")/.."
unformatted=$(gofmt -l cmd)
if [ -n "$unformatted" ]; then
    printf 'Go files need formatting:\n%s\n' "$unformatted" >&2
    exit 1
fi

go vet ./...
go test ./...
test "$(go run ./cmd/bento)" = Bento
