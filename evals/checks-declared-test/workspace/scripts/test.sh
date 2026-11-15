#!/bin/sh
# The project's test entry point: unit and corpus tests. A passing run is
# recorded for the pre-push hook.
set -e
cd "$(dirname "$0")/.."
go vet -tags corpus ./...
go test -count=1 -tags corpus ./...
date -u +%s > .last-test-pass
