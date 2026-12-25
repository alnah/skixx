//go:build windows

package main

import "testing"

func TestParseTasklistMemoryFormats(t *testing.T) {
	tests := []struct {
		raw  string
		want int64
	}{
		{raw: "12 K", want: 12 * 1024},
		{raw: "12,345 K", want: 12345 * 1024},
		{raw: "12 345 K", want: 12345 * 1024},
		{raw: "12\u00a0345 K", want: 12345 * 1024},
		{raw: "8 M", want: 8 * 1024 * 1024},
		{raw: "", want: -1},
		{raw: "bad", want: -1},
	}
	for _, tt := range tests {
		if got := parseTasklistMemory(tt.raw); got != tt.want {
			t.Fatalf("parseTasklistMemory(%q) = %d, want %d", tt.raw, got, tt.want)
		}
	}
}
