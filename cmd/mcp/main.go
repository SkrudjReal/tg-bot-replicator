package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"tg-bot-replicator/internal/userclient"
)

func main() {
	if len(os.Args) != 2 || (os.Args[1] != "login" && os.Args[1] != "serve") {
		fmt.Fprintln(os.Stderr, "usage: tg-mcp login|serve")
		os.Exit(2)
	}
	login := os.Args[1] == "login"
	c, err := userclient.Load(!login)
	if err == nil {
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		err = userclient.Run(ctx, c, login)
		stop()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
