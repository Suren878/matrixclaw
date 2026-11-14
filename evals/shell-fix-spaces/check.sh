set -e
src=$(mktemp -d)
dest=$(mktemp -d)
printf one > "$src/a file.txt"
printf two > "$src/b.txt"
printf three > "$src/c d e.md"
bash ./backup.sh "$src" "$dest"
test "$(cat "$dest/a file.txt.bak")" = one
test "$(cat "$dest/b.txt.bak")" = two
test "$(cat "$dest/c d e.md.bak")" = three
test "$(ls "$dest" | wc -l)" -eq 3
