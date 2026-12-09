// Skylark Travel: the API on one port, the test controls on another.
package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"skylark/src/app"
)

const (
	apiAddress      = ":4105"
	controlsAddress = ":4205"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "health" {
		healthy()
		return
	}
	data, err := os.ReadFile(os.Getenv("TRAVEL_DATA"))
	if err != nil {
		log.Fatal(err)
	}
	travel, err := app.New(app.Options{
		File: os.Getenv("TRAVEL_FILE"), Data: data,
		KeyID: needed("TRAVEL_ACCESS_KEY_ID"), Secret: needed("TRAVEL_SECRET_ACCESS_KEY"),
		Real: time.Now, Again: []time.Duration{10 * time.Second, 60 * time.Second}, NewID: app.RandomID,
	})
	if err != nil {
		log.Fatal(err)
	}
	failed := make(chan error)
	for address, handler := range map[string]http.Handler{apiAddress: travel.API, controlsAddress: travel.Controls} {
		server := &http.Server{Addr: address, Handler: handler, ReadHeaderTimeout: 10 * time.Second}
		go func() { failed <- server.ListenAndServe() }()
	}
	log.Fatal(<-failed)
}

func needed(name string) string {
	value := os.Getenv(name)
	if value == "" {
		log.Fatal(name + " is not set")
	}
	return value
}

// healthy is the image's health check, since the image has no other program in it.
func healthy() {
	answer, err := http.Get("http://127.0.0.1" + controlsAddress + "/health")
	if err != nil || answer.StatusCode != http.StatusOK {
		log.Fatal("not healthy")
	}
}
