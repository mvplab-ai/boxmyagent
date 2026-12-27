package buildinfo

import (
	"bytes"
	"fmt"
	"runtime"
	"testing"
)

func TestVersionOutput(t *testing.T) {
	platform := runtime.GOOS + "/" + runtime.GOARCH
	for _, name := range []string{"boxmyagent", "boxmyagent-mcp", "boxmyagentd"} {
		text := fmt.Sprintf("%s %s %s commit=%s\n", name, Version, platform, Commit)
		data := fmt.Sprintf("{\"name\":%q,\"version\":%q,\"platform\":%q,\"commit\":%q}\n", name, Version, platform, Commit)
		for _, verb := range []string{"--version", "version"} {
			for _, args := range [][]string{{verb}, {"--json", verb}, {verb, "--json"}} {
				var out bytes.Buffer
				handled, err := Report(&out, name, args)
				want := text
				if len(args) == 2 {
					want = data
				}
				if !handled || err != nil || out.String() != want {
					t.Errorf("version request %s %q: handled=%v error=%v output=%q", name, args, handled, err, out.String())
				}
			}
		}
	}
}

func TestVersionLeavesOtherInvocationsUntouched(t *testing.T) {
	for _, args := range [][]string{
		nil, {"--json"}, {"--json", "--json"}, {"serve", "--version"}, {"mcp"},
		{"run", "--", "--version"}, {"--", "version"}, {"--version", "2"},
		{"agents", "get", "agent_A", "--version", "2"}, {"version", "--json", "--debug"},
	} {
		var out bytes.Buffer
		handled, err := Report(&out, "boxmyagent", args)
		if handled || err != nil || out.Len() != 0 {
			t.Errorf("intercepted %q: handled=%v error=%v output=%q", args, handled, err, out.String())
		}
	}
}
