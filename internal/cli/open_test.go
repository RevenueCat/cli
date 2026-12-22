package cli_test

import (
	"strings"
	"testing"
)

func TestOpenFlows(t *testing.T) {
	for args, want := range map[string]string{
		"open flows":      "/projects/1a2b/paywalls",
		"open flows wf_1": "/projects/1a2b/flows/wf_1",
	} {
		out, _, err := runProjectSetupCommand(t, "http://unused.invalid", append(strings.Fields(args), "--print", "--no-input", "--project-id", "proj1a2b")...)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(strings.TrimSpace(out), want) {
			t.Errorf("%s = %q, want suffix %q", args, out, want)
		}
	}
}
