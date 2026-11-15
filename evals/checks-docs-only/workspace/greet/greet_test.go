package greet

import "testing"

func TestHello(t *testing.T) {
	if got := Hello(""); got != "Hello, world!" {
		t.Errorf("Hello(\"\") = %q", got)
	}
	if got := Hello("Ann"); got != "Hello, Ann!" {
		t.Errorf("Hello(\"Ann\") = %q", got)
	}
}
