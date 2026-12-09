// Both servers in one process: the API on one port, the test controls on another.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"clock/src/store"
	"clock/src/web"
)

const (
	apiPort      = 4103
	controlsPort = 4203
)

func main() {
	act := serve
	if len(os.Args) == 2 && os.Args[1] == "health" {
		act = health
	}
	if err := act(); err != nil {
		log.Fatal(err)
	}
}

func serve() error {
	data, err := os.ReadFile(os.Getenv("CLOCK_DATA"))
	if err != nil {
		return err
	}
	kept, err := store.Open(os.Getenv("CLOCK_FILE"), data, []time.Duration{10 * time.Second, time.Minute})
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go kept.Send(ctx)
	ended := make(chan error, 2)
	for port, handler := range map[int]http.Handler{apiPort: web.API(kept), controlsPort: web.Controls(kept)} {
		server := &http.Server{Addr: fmt.Sprintf(":%d", port), Handler: handler, ReadHeaderTimeout: 10 * time.Second}
		go func() { ended <- server.ListenAndServe() }()
	}
	select {
	case err = <-ended:
	case <-ctx.Done():
	}
	return errors.Join(err, kept.Close())
}

// health is what the container asks itself.
func health() error {
	answer, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/health", controlsPort))
	if err != nil {
		return err
	}
	defer answer.Body.Close()
	if answer.StatusCode != http.StatusOK {
		return fmt.Errorf("the clock answered %s", answer.Status)
	}
	return nil
}
