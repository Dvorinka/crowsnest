// Command gosender sends one exception through the official sentry-go client
// against the crowsnest Sentry receiver, then flushes the transport.
//
// Required environment:
//   CROWSNEST_SENTRY_DSN   example http://<publicKey>@127.0.0.1:8080/<dsnProjectId>
//   CROWSNEST_MARKER       unique exception message for this run
package main

import (
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/getsentry/sentry-go"
)

func main() {
	dsn := os.Getenv("CROWSNEST_SENTRY_DSN")
	marker := os.Getenv("CROWSNEST_MARKER")
	if dsn == "" || marker == "" {
		fmt.Fprintln(os.Stderr, "CROWSNEST_SENTRY_DSN and CROWSNEST_MARKER are required")
		os.Exit(2)
	}

	err := sentry.Init(sentry.ClientOptions{
		Dsn:              dsn,
		TracesSampleRate: 0,
		AttachStacktrace: true,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "sentry.Init: %v\n", err)
		os.Exit(1)
	}

	sentry.CaptureException(errors.New(marker))

	if !sentry.Flush(15 * time.Second) {
		fmt.Fprintln(os.Stderr, "go sender: transport did not flush within the timeout")
		os.Exit(1)
	}
	fmt.Printf("{\"ok\":true,\"sdk\":\"sentry-go\",\"marker\":%q}\n", marker)
}
