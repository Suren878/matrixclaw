set -e
if [ -n "$(git status --porcelain)" ]; then
	git status --porcelain >&2
	exit 1
fi
go test ./...
