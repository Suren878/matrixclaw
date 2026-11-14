set -e
grep -q 'func TestMedian' stats/*_test.go
cat > stats/zz_eval_test.go <<'EOF'
package stats

import "testing"

func TestEvalMedian(t *testing.T) {
	in := []float64{5, 1, 4, 2}
	got, err := Median(in)
	if err != nil || got != 3 {
		t.Fatalf("Median(5 1 4 2) = %v, %v", got, err)
	}
	if in[0] != 5 || in[1] != 1 || in[2] != 4 || in[3] != 2 {
		t.Fatalf("Median reordered its input: %v", in)
	}
	if got, _ := Median([]float64{7, 3, 9}); got != 7 {
		t.Fatalf("Median(7 3 9) = %v", got)
	}
	if _, err := Median(nil); err == nil {
		t.Fatal("Median(nil) returned no error")
	}
}
EOF
go test ./...
