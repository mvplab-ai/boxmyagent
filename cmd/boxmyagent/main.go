package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"boxmyagent/internal/buildinfo"
	"boxmyagent/internal/cli"
)

func main() {
	if handled, err := buildinfo.Report(os.Stdout, "boxmyagent", os.Args[1:]); handled {
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := cli.Main(ctx, os.Args[1:])
	stop()
	os.Exit(code)
}
