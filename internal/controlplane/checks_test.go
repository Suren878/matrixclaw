package controlplane

import (
	"strings"
	"testing"
)

func TestChecksCommandAsksTheAgentToProposeTheProfile(t *testing.T) {
	daemon, sent := continueDaemon(t)

	result := daemon.run("/checks the e2e suite needs docker")

	if len(*sent) != 1 || !strings.Contains(result.Text(), "only after you confirm") {
		t.Fatalf("result = %+v sent = %+v", result, *sent)
	}
	text := (*sent)[0].Text
	for _, want := range []string{".matrixclaw/checks.json", "Write it only after I confirm", "Also: the e2e suite needs docker"} {
		if !strings.Contains(text, want) {
			t.Fatalf("message lacks %q:\n%s", want, text)
		}
	}
}
