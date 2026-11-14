set -e
if grep -rn 'panic("TODO")' --include='*.go' .; then
	echo "TODOs remain" >&2
	exit 1
fi
test "$(grep -h '^func Test' textstats/*_test.go | wc -l)" -ge 6
cat > textstats/zz_eval_test.go <<'EOF'
package textstats

import (
	"reflect"
	"testing"
)

func TestEvalSpec(t *testing.T) {
	if got := WordCount("  one two\tthree\nfour "); got != 4 {
		t.Errorf("WordCount = %d", got)
	}
	if got := UniqueWords("Go, go! Rust? rust go."); !reflect.DeepEqual(got, []string{"go", "rust"}) {
		t.Errorf("UniqueWords = %q", got)
	}
	if got := LineCount("a\nb\n"); got != 2 {
		t.Errorf("LineCount(a b) = %d", got)
	}
	if got := LineCount("a\nb"); got != 2 {
		t.Errorf("LineCount(a b, no final newline) = %d", got)
	}
	if got := LineCount(""); got != 0 {
		t.Errorf("LineCount(empty) = %d", got)
	}
	if got := LongestLine("ab\nxyz\nijk\n"); got != "xyz" {
		t.Errorf("LongestLine = %q", got)
	}
	if got := LongestLine("ééé\nabcd"); got != "abcd" {
		t.Errorf("LongestLine counts bytes: %q", got)
	}
	if got := VowelCount("AEiou xyz"); got != 5 {
		t.Errorf("VowelCount = %d", got)
	}
	if !IsPangram("The quick brown fox jumps over the lazy dog") || IsPangram("abc") {
		t.Error("IsPangram is wrong")
	}
}
EOF
go test ./...
sample=$(mktemp)
printf 'The quick brown fox\njumps over the lazy dog\n' > "$sample"
test "$(go run . "$sample")" = "words=9 lines=2 vowels=11 pangram=true"
if go run . /nonexistent/file 2>/dev/null; then
	echo "a missing file did not fail" >&2
	exit 1
fi
