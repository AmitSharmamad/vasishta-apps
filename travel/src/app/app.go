// Package app puts the rules behind two HTTP servers and keeps their state in one file.
package app

import (
	"net/http"
	"time"

	"skylark/src/signature"
)

// Options is all that differs between a real app and one in a test.
type Options struct {
	// File is where the state is kept, and Data the starting data as JSON.
	File string
	Data []byte
	// KeyID and Secret sign the requests to the API.
	KeyID, Secret string
	// Real is the real clock, and Again the waits before a failed delivery is sent again.
	Real  func() time.Time
	Again []time.Duration
	// NewID names each delivery.
	NewID func() string
}

// App is both servers over one store.
type App struct {
	API, Controls http.Handler
	store         *Store
}

// New opens the file and is ready to serve.
func New(options Options) (*App, error) {
	sender := NewSender(options.Real, options.Again, options.NewID)
	store, err := Open(options.File, options.Data, options.Real, sender)
	if err != nil {
		return nil, err
	}
	key := signature.Key{ID: options.KeyID, Secret: options.Secret, Region: "eu-1", Service: "skylark"}
	return &App{API: newAPI(store, key, options.Real), Controls: newControls(store, sender), store: store}, nil
}

// Close lets go of the file.
func (a *App) Close() error { return a.store.file.Close() }
