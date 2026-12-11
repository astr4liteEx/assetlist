package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeInventory(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "assetlist")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return real
}

func TestResolveBinAcceptsARelativePathEntry(t *testing.T) {
	root := t.TempDir()
	want := writeInventory(t, filepath.Join(root, "bin"))
	work := filepath.Join(root, "work")
	if err := os.Mkdir(work, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(work)
	t.Setenv("PATH", "../bin")

	got, err := ResolveBin("")
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(got) || got != want {
		t.Fatalf("bin = %q, want absolute %q", got, want)
	}
	result := Client{Bin: got}.Run(context.Background(), []string{"component", "get"})
	if !result.OK() {
		t.Fatalf("resolved command did not run: %#v, %q", result, result.Message())
	}
}

func TestResolveBinAcceptsAnAbsolutePathEntry(t *testing.T) {
	dir := t.TempDir()
	want := writeInventory(t, dir)
	t.Setenv("PATH", dir)

	got, err := ResolveBin("assetlist")
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("bin = %q, want %q", got, want)
	}
}

func TestResolveBinAcceptsAPathWithSpaces(t *testing.T) {
	root := t.TempDir()
	want := writeInventory(t, filepath.Join(root, "bin with spaces"))
	work := filepath.Join(root, "work")
	if err := os.Mkdir(work, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(work)
	t.Setenv("PATH", "../bin with spaces")

	got, err := ResolveBin("assetlist")
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("bin = %q, want %q", got, want)
	}
	result := Client{Bin: got}.Run(context.Background(), []string{"component", "get"})
	if !result.OK() {
		t.Fatalf("resolved command did not run: %#v, %q", result, result.Message())
	}
}

func TestResolveBinReportsAMissingInventory(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	_, err := ResolveBin("assetlist")
	if err == nil || !strings.Contains(err.Error(), "not found on PATH") {
		t.Fatalf("err = %v", err)
	}
}

func TestResolveBinReportsANonExecutableFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "assetlist")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := ResolveBin(path)
	if err == nil || !strings.Contains(err.Error(), "not executable") {
		t.Fatalf("err = %v", err)
	}
}

func TestClientRunNamesTheFileAndCapturesBothStreams(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "assetlist")
	script := "#!/bin/sh\nprintf 'args: %s\\n' \"$*\"\nprintf 'the problem\\n' >&2\nexit 3\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	client := Client{Bin: bin, File: "project.assetlist.jsonl"}
	result := client.Run(context.Background(), []string{"component", "verify", "C-001", "--note", "checked"})
	if result.Code != 3 || result.Err == nil {
		t.Fatalf("result = %#v", result)
	}
	if !strings.Contains(result.Stdout, "--file project.assetlist.jsonl component verify C-001 --note checked") {
		t.Errorf("stdout = %q", result.Stdout)
	}
	if result.Stderr != "the problem\n" || result.Message() != "the problem" {
		t.Errorf("stderr = %q, message = %q", result.Stderr, result.Message())
	}
	if !strings.Contains(strings.Join(result.Args, " "), "--file project.assetlist.jsonl component verify") {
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
		case "ASSETLIST_BIN":
			return "/step/bin/assetlist"
		case "ASSETLIST_FILE":
			return "named.jsonl"
		}
		return ""
	}
	if got := BinFromEnv(getenv); got != "/step/bin/assetlist" {
		t.Errorf("bin = %q", got)
	}
	if got := DefaultFile(getenv); got != "named.jsonl" {
		t.Errorf("file = %q", got)
	}
	empty := func(string) string { return "" }
	if got := DefaultFile(empty); got != "assetlist.jsonl" {
		t.Errorf("default file = %q", got)
	}
	if got := BinFromEnv(empty); got != "assetlist" {
		t.Errorf("default bin = %q", got)
	}
}

func TestComponentGetSkipsSharedObservationEvidence(t *testing.T) {
	text := `{"kind":"inventory-component","schema_version":1,"id":"C-001","type":"software","asset_id":"A-001","identity":{"product":"nginx","version":"1.24"}}` + "\n" +
		`{"kind":"observation","schema_version":1,"scanner":"nessus","check_id":"100003","title":"a claim","target":{"host":"web01.example.test"},"component_id":"C-001"}` + "\n"
	var components []*Component
	warnings, err := decodeLines(text, &components)
	if err != nil {
		t.Fatalf("decodeLines: %v", err)
	}
	if len(warnings) != 0 || len(components) != 1 || components[0].ID != "C-001" {
		t.Fatalf("components = %#v, warnings = %v", components, warnings)
	}
}

func TestComponentGetRefusesAnUnknownViewVersion(t *testing.T) {
	text := `{"kind":"inventory-component","schema_version":1,"view_version":2,"id":"C-001","type":"software","asset_id":"A-001","identity":{"product":"nginx","version":"1.24"}}` + "\n"
	var components []*Component
	_, err := decodeLines(text, &components)
	if err == nil || !strings.Contains(err.Error(), "view version 2") {
		t.Fatalf("err = %v, want an unknown view version", err)
	}
}
