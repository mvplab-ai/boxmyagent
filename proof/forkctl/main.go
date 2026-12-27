// forkctl handles one offline trial transition. The service does not expose
// these operations to sandbox users or accept proof data over HTTP.
package main

import (
	"boxmyagent/internal/server"
	"fmt"
	"os"
)

func main() {
	if err := server.RunForkTrial(os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "fork controller refused transition:", err)
		os.Exit(1)
	}
}
