// Package buildinfo reports the identity of a local BoxMyAgent binary.
package buildinfo

import (
	"encoding/json"
	"fmt"
	"io"
	"runtime"
)

// Release builds set these values with the Go linker's -X option.
var (
	Version = "dev"
	Commit  = "unknown"
)

// Report handles only a top-level version request. Nested flags such as
// "agents get ID --version 2" and arguments after "--" belong to the CLI.
func Report(w io.Writer, name string, args []string) (bool, error) {
	asJSON := len(args) == 2
	if asJSON {
		switch {
		case args[0] == "--json":
			args = args[1:]
		case args[1] == "--json":
			args = args[:1]
		}
	}
	if len(args) != 1 || (args[0] != "--version" && args[0] != "version") {
		return false, nil
	}

	platform := runtime.GOOS + "/" + runtime.GOARCH
	if asJSON {
		return true, json.NewEncoder(w).Encode(struct {
			Name     string `json:"name"`
			Version  string `json:"version"`
			Platform string `json:"platform"`
			Commit   string `json:"commit"`
		}{name, Version, platform, Commit})
	}
	_, err := fmt.Fprintf(w, "%s %s %s commit=%s\n", name, Version, platform, Commit)
	return true, err
}
