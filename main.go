// Command fastag-toll-reconciliation-overcharge reconciles a fleet's FASTag
// statements: it reads the issuer's CSV, ties each toll to a truck and a trip,
// flags double deductions, wrong-class charges and unknown plazas against the
// fees the owner has entered, prepares a plaza-wise dispute note, tracks
// e-notice deadlines and adds up toll cost per truck and per trip.
//
// It is one binary with no dependencies outside the Go standard library. It
// serves a small web interface on the loopback address and keeps everything
// in one JSON file on the same machine. It makes no outbound network
// connection: nothing is sent to a bank, NPCI, NHAI or anyone else.
package main

import (
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"time"
)

//go:embed web
var webFiles embed.FS

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "address to listen on; loopback only unless you deliberately change it")
	data := flag.String("data", "./fastag-toll-reconciliation-overcharge-data.json", "path to the local data file")
	flag.Parse()
	if err := run(*addr, *data); err != nil {
		log.Fatalf("fastag-toll-reconciliation-overcharge: %v", err)
	}
}

func run(addr, data string) error {
	store, err := OpenStore(data)
	if err != nil {
		return err
	}
	ui, err := fs.Sub(webFiles, "web")
	if err != nil {
		return fmt.Errorf("could not open the embedded interface: %w", err)
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("could not listen on %s: %w", addr, err)
	}
	server := &http.Server{
		Handler:           NewServer(store, ui),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	out := log.New(os.Stdout, "", 0)
	out.Printf("FASTag toll reconciliation")
	out.Printf("  open      http://%s", listener.Addr().String())
	out.Printf("  data file %s", store.Path())
	out.Printf("  offline   nothing is sent anywhere; stop with Ctrl-C")
	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
