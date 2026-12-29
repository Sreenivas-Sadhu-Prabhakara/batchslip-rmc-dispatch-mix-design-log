// Command batchslip-rmc-dispatch-mix-design-log is BatchSlip, a dispatch and
// mix-design log for a small ready-mix concrete plant. It keeps the approved
// mix designs, issues a numbered dispatch slip for every truck with the mix
// revision sealed into it, and rolls the slips up into the daily production
// record and the concrete delivered to each customer.
//
// It is one binary with no dependencies outside the Go standard library. It
// serves a small web interface on the loopback address and keeps everything
// in one JSON file on the same machine. It makes no outbound network
// connection of any kind.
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
	data := flag.String("data", "./batchslip-rmc-dispatch-mix-design-log-data.json", "path to the local data file")
	flag.Parse()

	if err := run(*addr, *data); err != nil {
		log.Fatalf("batchslip: %v", err)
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
		Handler:           NewServer(store, ui, time.Now),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	out := log.New(os.Stdout, "", 0)
	out.Printf("BatchSlip: RMC dispatch and mix-design log")
	out.Printf("  open      http://%s", listener.Addr().String())
	out.Printf("  data file %s", store.Path())
	out.Printf("  offline   nothing is sent anywhere; stop with Ctrl-C")
	if v := store.Verify(); !v.OK {
		out.Printf("  WARNING   the book does not verify: %s", v.Problem)
	}
	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
