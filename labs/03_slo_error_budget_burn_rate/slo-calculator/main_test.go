package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRun_CalculatesCSVWindow(t *testing.T) {
	input := strings.NewReader(`timestamp,received_at,good,total
2026-09-08T10:00:00Z,2026-09-08T10:00:10Z,9,10
2026-09-08T10:01:00Z,2026-09-08T10:01:10Z,10,10
`)
	var output bytes.Buffer
	err := run([]string{
		"-start", "2026-09-08T10:00:00Z",
		"-end", "2026-09-08T10:02:00Z",
		"-objective", "0.9",
		"-step", "1m",
		"-allowed-lateness", "30s",
	}, input, &output)
	if err != nil {
		t.Fatalf("run() error = %v", err)
	}

	for _, expected := range []string{
		"good / total: 19 / 20 (95.0000%)",
		"burn rate: 0.500x",
		"time to exhaustion: 2m0s",
		"samples: expected=2 present=2 missing=0 coverage=100.00%",
	} {
		if !strings.Contains(output.String(), expected) {
			t.Fatalf("output does not contain %q:\n%s", expected, output.String())
		}
	}
}

func TestReadSamples_RequiresColumns(t *testing.T) {
	_, err := readSamples(strings.NewReader("timestamp,good,total\n"))
	if err == nil || !strings.Contains(err.Error(), `missing "received_at"`) {
		t.Fatalf("readSamples() error = %v, want missing received_at", err)
	}
}
