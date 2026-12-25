package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/lizhian/oce-go/internal/app"
)

var version = "dev"
var commit = "unknown"

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := app.Run(ctx, os.Args[1:], version, commit); err != nil {
		fmt.Fprintln(os.Stderr, "oce-go:", err)
		os.Exit(1)
	}
}
