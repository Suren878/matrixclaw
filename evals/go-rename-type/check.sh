set -e
if grep -rnw --include='*.go' -e Item -e NewItem .; then
	echo "old names remain" >&2
	exit 1
fi
grep -q 'type Product struct' inventory/*.go
go vet ./...
go test ./...
test "$(go run .)" = "$(printf 'apple x3 = 1.50\npear x1 = 0.80\ntotal 2.30')"
