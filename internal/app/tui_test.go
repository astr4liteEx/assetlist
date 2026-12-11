package app

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/astr4liteEx/chainkit/cli"
	"github.com/astr4liteEx/chainkit/extension"
)

func TestCarryTUIFile(t *testing.T) {
	for _, c := range []struct {
		name string
		args []string
		want []string
	}{
		{"global before", []string{"--file", "A.jsonl", "tui"}, []string{"tui", "--file", "A.jsonl"}},
		{"global equals", []string{"--file=A.jsonl", "tui"}, []string{"tui", "--file", "A.jsonl"}},
		{"global after a bool", []string{"--json", "--file", "A.jsonl", "tui"}, []string{"--json", "tui", "--file", "A.jsonl"}},
		{"own file after", []string{"tui", "--file", "B.jsonl"}, []string{"tui", "--file", "B.jsonl"}},
		{"own file wins", []string{"--file", "A.jsonl", "tui", "--file", "B.jsonl"}, []string{"--file", "A.jsonl", "tui", "--file", "B.jsonl"}},
		{"no file", []string{"tui"}, []string{"tui"}},
		{"other command", []string{"--file", "A.jsonl", "asset", "get"}, []string{"--file", "A.jsonl", "asset", "get"}},
		{"file value looks like the command", []string{"--file", "tui", "asset", "get"}, []string{"--file", "tui", "asset", "get"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := carryTUIFile(c.args); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("carryTUIFile(%v) = %v, want %v", c.args, got, c.want)
			}
		})
	}
}

func TestRunCarriesTheGlobalFileToTUI(t *testing.T) {
	toolDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(toolDir, "assetlist-tui"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		args []string
		want []string
	}{
		{"global before", []string{"--file", "A.jsonl", "tui"}, []string{"--file", "A.jsonl"}},
		{"global equals", []string{"--file=A.jsonl", "tui"}, []string{"--file", "A.jsonl"}},
		{"own file after", []string{"tui", "--file", "B.jsonl"}, []string{"--file", "B.jsonl"}},
		{"own file wins", []string{"--file", "A.jsonl", "tui", "--file", "B.jsonl"}, []string{"--file", "B.jsonl"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			var got []string
			tool := NewTool()
			tool.Path = toolDir
			tool.RunExtension = func(_ context.Context, _ extension.Extension, args, _ []string, _ io.Reader, _, _ io.Writer) (int, error) {
				got = append([]string(nil), args...)
				return cli.ExitOK, nil
			}
			var stdout, stderr bytes.Buffer
			code := runTool(context.Background(), tool, c.args, strings.NewReader(""), &stdout, &stderr)
			if code != cli.ExitOK {
				t.Fatalf("exit = %d, stderr = %q", code, stderr.String())
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("extension args = %v, want %v", got, c.want)
			}
		})
	}
}
