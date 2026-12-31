// Command jlandrelay is the relay that lets JukaLand sessions cross the
// internet.
//
// Two handhelds on the same Wi-Fi talk to each other directly. Two handhelds
// in different homes cannot: neither has a public address, and home routers
// refuse incoming connections. A relay is one address both of them can reach.
//
//	host:  shows a five-character code, keeps a hook open, answers what
//	       arrives through its own session server
//	relay: hands each request to the host and carries its answer back
//	joiner: sends the same /api/jland/... requests it would on the LAN, to
//	       the relay, with the code
//
// The relay never reads a world or a message: a request is a method, a path
// and a body it moves from one side to the other, and it forgets a room 30
// minutes after the host stops calling.
//
// Run it anywhere both players can reach:
//
//	go run ./cmd/jlandrelay -addr :8325
//
// Put it behind https (a reverse proxy, or its own certificate) and put that
// address into JukaLand → Session → Internet relay on both devices. Plain
// http is for testing on a phone or on the same machine.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"jukahub/JukaHub/internal/jlandrelay"
)

func main() {
	addr := flag.String("addr", ":8325", "address to listen on (host:port)")
	flag.Parse()

	store := jlandrelay.NewStore()
	srv := &http.Server{
		Addr:    *addr,
		Handler: store.Handler(),
		// A hook waits DefaultHookWait (20 s) for work and a call waits for
		// the host behind it, so the write deadline has to clear both.
		ReadHeaderTimeout: 10 * time.Second,
		WriteTimeout:      90 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	done := make(chan struct{})
	go func() {
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
		<-sig
		log.Print("jland relay: stopping")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(ctx)
		close(done)
	}()

	log.Printf("jland relay: listening on %s (rooms idle out after %s)", *addr, jlandrelay.RoomIdle)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		fmt.Fprintln(os.Stderr, "jland relay:", err)
		os.Exit(1)
	}
	<-done
}
