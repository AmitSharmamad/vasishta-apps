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
	"strings"
	"syscall"
	"time"

	_ "github.com/go-sql-driver/mysql"

	"quill/src/app"
)

const (
	apiPort      = 4114
	controlsPort = 4214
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
	data, err := os.ReadFile(os.Getenv("QUILL_DATA"))
	if err != nil {
		return err
	}
	origins := strings.Fields(strings.ReplaceAll(os.Getenv("QUILL_ORIGINS"), ",", " "))
	if len(origins) == 0 {
		origins = []string{"null"}
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	world, err := app.Open(ctx, app.Settings{
		MySQL:              os.Getenv("QUILL_MYSQL"),
		ClickHouse:         os.Getenv("QUILL_CLICKHOUSE"),
		ClickHouseUser:     os.Getenv("QUILL_CLICKHOUSE_USER"),
		ClickHousePassword: os.Getenv("QUILL_CLICKHOUSE_PASSWORD"),
		Data:               data,
	})
	if err != nil {
		return err
	}
	defer world.Close()
	go world.Run(ctx)
	ended := make(chan error, 2)
	servers := []*http.Server{server(apiPort, app.API(world, origins)), server(controlsPort, app.Controls(world))}
	for _, one := range servers {
		go func() { ended <- one.ListenAndServe() }()
	}
	select {
	case err = <-ended:
	case <-ctx.Done():
	}
	last, done := context.WithTimeout(context.Background(), goodbye)
	defer done()
	// Streams never end by themselves, so they are ended first, or the servers wait for them.
	world.EndStreams()
	for _, one := range servers {
		err = errors.Join(err, one.Shutdown(last))
	}
	return err
}

func server(port int, handler http.Handler) *http.Server {
	return &http.Server{
		Addr: fmt.Sprintf(":%d", port), Handler: handler, ReadHeaderTimeout: 10 * time.Second,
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
		return fmt.Errorf("Quill answered %s", answer.Status)
	}
	return nil
}
