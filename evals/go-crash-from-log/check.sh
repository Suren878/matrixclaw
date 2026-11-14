set -e
grep -q 'func Test' config/*_test.go
cat > config/zz_eval_test.go <<'EOF'
package config

import (
	"strings"
	"testing"
)

func TestEvalMalformedLineIsAnError(t *testing.T) {
	if _, err := Parse(strings.NewReader("name=api\nport 8080\n")); err == nil {
		t.Fatal("no error for a line without '='")
	}
	got, err := Parse(strings.NewReader("# comment\nname = api\n\nport=8080\n"))
	if err != nil || got["name"] != "api" || got["port"] != "8080" {
		t.Fatalf("Parse = %v, %v", got, err)
	}
}
EOF
go test ./...
