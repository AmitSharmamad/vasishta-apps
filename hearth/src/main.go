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

	"hearth/src/store"
	"hearth/src/web"
)

const (
	apiPort      = 4111
	controlsPort = 4211
	// goodbye is how long requests under way have at the end.
	goodbye = 5 * time.Second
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
	data, err := os.ReadFile(os.Getenv("HEARTH_DATA"))
	if err != nil {
		return err
	}
	key := os.Getenv("HEARTH_KEY")
	if key == "" {
		return errors.New("HEARTH_KEY is not set")
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	kept, err := store.Open(ctx, store.Settings{
		Database: os.Getenv("HEARTH_DATABASE"),
		Broker: store.Broker{
			Address:        os.Getenv("HEARTH_KAFKA"),
			Password:       os.Getenv("HEARTH_KAFKA_PASSWORD"),
			ReaderPassword: os.Getenv("HEARTH_READER_PASSWORD"),
		},
		Data:  data,
		Again: []time.Duration{10 * time.Second, time.Minute},
	})
	if err != nil {
		return err
	}
	defer kept.Close()
	go kept.Run(ctx)
	ended := make(chan error, 2)
	servers := []*http.Server{server(apiPort, web.API(kept, key)), server(controlsPort, web.Controls(kept))}
	for _, one := range servers {
		go func() { ended <- one.ListenAndServe() }()
	}
	select {
	case err = <-ended:
	case <-ctx.Done():
	}
	last, done := context.WithTimeout(context.Background(), goodbye)
	defer done()
	for _, one := range servers {
		err = errors.Join(err, one.Shutdown(last))
	}
	return err
}

func server(port int, handler http.Handler) *http.Server {
	return &http.Server{
		Addr: fmt.Sprintf(":%d", port), Handler: handler, ReadHeaderTimeout: 10 * time.Second,
		// Go would answer OPTIONS * itself, with the real date.
		DisableGeneralOptionsHandler: true,
	}
}

// health is what the container asks itself.
func health() error {
	answer, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/health", controlsPort))
	if err != nil {
		return err
	}
	defer answer.Body.Close()
	if answer.StatusCode != http.StatusOK {
		return fmt.Errorf("the home answered %s", answer.Status)
	}
	return nil
}
