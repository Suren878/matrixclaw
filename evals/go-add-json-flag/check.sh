set -e
test "$(go run .)" = "$(printf 'alice (admin)\nbob (viewer)\ncarol (editor)')"
go run . -json | python3 -c '
import json, sys
users = json.load(sys.stdin)
assert users == [{"name": "alice", "role": "admin"}, {"name": "bob", "role": "viewer"}, {"name": "carol", "role": "editor"}], users
'
