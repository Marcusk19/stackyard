// Stackyard is a web dashboard for compose stacks.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Marcusk19/stackyard/internal/compose"
	"github.com/Marcusk19/stackyard/internal/server"
	"github.com/Marcusk19/stackyard/internal/stack"
	"github.com/Marcusk19/stackyard/web"
)

func main() {
	log.SetFlags(0)
	if err := run(); err != nil {
		log.Fatalf("stackyard: %v", err)
	}
}

func run() error {
	listen := flag.String("listen", "127.0.0.1:8420", "address to listen on")
	data := flag.String("data", "", "file that remembers your stacks (default: your config directory)")
	stacks := ""
	flag.Func("stacks", "`folder` that every stack must be in, and where Add stack starts looking (default: no limit, starting in your home folder)", func(v string) (err error) {
		if v == "" {
			return errors.New("name a folder, or leave the flag out for no limit")
		}
		stacks, err = filepath.Abs(v)
		return err
	})
	flag.Parse()
	if flag.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", flag.Arg(0))
	}
	password := os.Getenv("STACKYARD_PASSWORD")

	host, _, err := net.SplitHostPort(*listen)
	if err != nil {
		return err
	}
	if password == "" && !server.IsLoopback(host) {
		return errors.New("anyone who can open Stackyard controls your containers. Set STACKYARD_PASSWORD to listen on " + *listen)
	}
	if *data == "" {
		dir, err := os.UserConfigDir()
		if err != nil {
			return err
		}
		*data = filepath.Join(dir, "stackyard", "stacks.json")
	}
	registry, err := stack.Open(*data)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	engines := compose.Detect(ctx)
	var names []string
	for _, e := range engines {
		names = append(names, e.Label)
	}
	if len(names) == 0 {
		names = []string{"none found. Install Docker Compose (Podman needs it too) or nerdctl, then restart"}
	}

	assets, err := fs.Sub(web.Dist, "dist")
	if err != nil {
		return err
	}
	srv := server.New(registry, engines, password, stacks, assets)
	srv.Watch(ctx)

	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		return err
	}
	log.Printf("Stackyard is at http://%s\nEngines: %s\nStacks saved in %s", ln.Addr(), strings.Join(names, ", "), *data)

	hs := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		// Open streams end when the server is asked to stop.
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
	failed := make(chan error, 1)
	go func() { failed <- hs.Serve(ln) }()
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	stop() // a second Ctrl-C quits at once

	wait, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	log.Print("Stopping. Waiting for running jobs to finish.")
	srv.Jobs().Shutdown(wait)
	return hs.Shutdown(wait)
}
