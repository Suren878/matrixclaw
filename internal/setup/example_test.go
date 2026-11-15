package setup

import "testing"

func TestExampleSetupLoads(t *testing.T) {
	cfg, err := NewFileStore("../../setup.example.json").Load()
	if err == nil {
		err = cfg.Validate()
	}
	if err != nil {
		t.Fatal(err)
	}
}
