package main

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"
)

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

func TestCLI(t *testing.T) {
	data, err := os.ReadFile("../lab/stack.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := run(nil, bytes.NewReader(data), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), "flowchart LR\n") {
		t.Fatal(out.String())
	}
	for _, args := range [][]string{{"-input", "/does-not-exist"}, {"unexpected"}, {"-unknown"}} {
		if err := run(args, bytes.NewReader(data), &out); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
	if err := run(nil, bytes.NewReader(data), brokenWriter{}); err == nil {
		t.Fatal("lost output error")
	}
}
