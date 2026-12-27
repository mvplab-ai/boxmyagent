// Command boxmyagent-mcp exposes the remote-only, grant-scoped stdio adapter.
package main

import (
	"context"
	"fmt"
	"os"

	"boxmyagent/internal/buildinfo"
	"boxmyagent/internal/mcp"
)

func main() {
	handled, err := buildinfo.Report(os.Stdout, "boxmyagent-mcp", os.Args[1:])
	if !handled {
		err = mcp.Main(context.Background(), os.Stdin, os.Stdout)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
