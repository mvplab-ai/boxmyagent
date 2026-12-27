// The image entrypoint is never exposed as a controller action. Exactly one
// private Docker attach stream owns the guest process and its command IDs.
package main

import (
	"boxmyagent/internal/runtime"
	"os"
)

func main() {
	if len(os.Args) != 3 || runtime.ServeGuest(os.Args[1], os.Args[2] == "true") != nil {
		os.Exit(1)
	}
}
