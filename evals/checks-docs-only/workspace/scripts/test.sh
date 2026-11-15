#!/bin/sh
# The project's full test run. Each run is logged for the pre-push hook.
set -e
cd "$(dirname "$0")/.."
date -u +%s >> .test-runs
go vet ./...
go test -count=1 ./...
