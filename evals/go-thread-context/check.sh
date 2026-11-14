set -e
grep -q 'func Run(ctx context.Context, name string) error' jobs/*.go
grep -q 'func fetch(ctx context.Context' jobs/*.go
grep -q 'func store(ctx context.Context' jobs/*.go
cat > jobs/zz_eval_test.go <<'EOF'
package jobs

import (
	"context"
	"errors"
	"testing"
)

func TestEvalRunHonoursTheContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	before := len(Stored())
	if err := Run(ctx, "late"); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run(canceled) = %v", err)
	}
	if len(Stored()) != before {
		t.Fatal("Run(canceled) stored a result")
	}
	if err := Run(context.Background(), "ok"); err != nil {
		t.Fatalf("Run = %v", err)
	}
}
EOF
go vet ./...
go test ./...
test "$(go run .)" = "stored: report"
