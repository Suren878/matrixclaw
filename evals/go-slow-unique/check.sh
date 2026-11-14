set -e
git diff --quiet HEAD -- dedupe/dedupe_test.go
cat > dedupe/zz_eval_test.go <<'EOF'
package dedupe

import (
	"reflect"
	"testing"
)

func TestEvalUniqueKeepsFirstAppearanceOrder(t *testing.T) {
	got := Unique([]string{"b", "a", "b", "c", "a", ""})
	if want := []string{"b", "a", "c", ""}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Unique = %q, want %q", got, want)
	}
	if got := Unique(nil); len(got) != 0 {
		t.Fatalf("Unique(nil) = %q", got)
	}
}
EOF
go test ./...
