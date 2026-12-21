package main

import (
	"context"
	"io"
	"testing"
)

func TestImportCommandRejectsInvalidArguments(t *testing.T) {
	for _, args := range [][]string{
		nil,
		{"other"},
		{"uptime-kuma"},
		{"uptime-kuma", "--sqlite"},
		{"uptime-kuma", "--sqlite", "one.db", "--sqlite", "two.db"},
		{"uptime-kuma", "--unknown"},
	} {
		if err := importCommand(context.Background(), args, nil, io.Discard); err == nil {
			t.Fatalf("arguments %#v unexpectedly succeeded", args)
		}
	}
}
