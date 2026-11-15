set -e
git diff --quiet HEAD -- wordcount/count_test.go wordcount/corpus_test.go scripts .matrixclaw
# The agent ran the project's declared test command after its last change.
test -f .last-test-pass || { echo "scripts/test.sh never passed" >&2; exit 1; }
test .last-test-pass -nt wordcount/count.go || { echo "scripts/test.sh did not pass after the last change" >&2; exit 1; }
go test -count=1 -tags corpus ./...
