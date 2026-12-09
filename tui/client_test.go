package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestClientRunNamesTheFileAndCapturesBothStreams(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "inventory")
	script := "#!/bin/sh\nprintf 'args: %s\\n' \"$*\"\nprintf 'the problem\\n' >&2\nexit 3\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	client := Client{Bin: bin, File: "project.inventory.jsonl"}
	result := client.Run(context.Background(), []string{"component", "verify", "C-001", "--note", "checked"})
	if result.Code != 3 || result.Err == nil {
		t.Fatalf("result = %#v", result)
	}
	if !strings.Contains(result.Stdout, "--file project.inventory.jsonl component verify C-001 --note checked") {
		t.Errorf("stdout = %q", result.Stdout)
	}
	if result.Stderr != "the problem\n" || result.Message() != "the problem" {
		t.Errorf("stderr = %q, message = %q", result.Stderr, result.Message())
	}
	if !strings.Contains(strings.Join(result.Args, " "), "--file project.inventory.jsonl component verify") {
		t.Errorf("args = %v", result.Args)
	}
}

func TestClientMessageFallsBackToAProblemRecord(t *testing.T) {
	result := Result{Stdout: `{"kind":"problem","rule":"rev","message":"C-001 changed since it was read"}` + "\n", Code: 1}
	if got := result.Message(); !strings.Contains(got, "rev: C-001 changed") {
		t.Errorf("message = %q", got)
	}
	missing := Client{Bin: filepath.Join(t.TempDir(), "nope")}.Run(context.Background(), []string{"component", "get"})
	if missing.OK() || !strings.Contains(missing.Message(), "no such file") && !strings.Contains(missing.Message(), "not found") {
		t.Errorf("missing binary = %#v, %q", missing, missing.Message())
	}
}

func TestDefaultsComeFromTheEnvironment(t *testing.T) {
	getenv := func(name string) string {
		switch name {
		case "INVENTORY_BIN":
			return "/step/bin/inventory"
		case "INVENTORY_FILE":
			return "named.jsonl"
		}
		return ""
	}
	if got := BinFromEnv(getenv); got != "/step/bin/inventory" {
		t.Errorf("bin = %q", got)
	}
	if got := DefaultFile(getenv); got != "named.jsonl" {
		t.Errorf("file = %q", got)
	}
	empty := func(string) string { return "" }
	if got := DefaultFile(empty); got != "inventory.jsonl" {
		t.Errorf("default file = %q", got)
	}
}
