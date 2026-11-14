set -e
if grep -rnE 'legacyTable|padLeftOld|oldSeparator' --include='*.go' .; then
	echo "unused code remains" >&2
	exit 1
fi
grep -q 'func padRight' format/*.go
grep -q 'func Table' format/*.go
go vet ./...
go test ./...
test "$(go run .)" = "$(printf 'name  qty\ntea   2  \ncups  10 ')"
