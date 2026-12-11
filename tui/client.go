package tui

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Runner runs one inventory command. The interface is what a test replaces;
// the real implementation is Client.
type Runner interface {
	Run(ctx context.Context, args []string) Result
}

// Result is one finished command.
type Result struct {
	Args   []string
	Stdout string
	Stderr string
	Code   int
	Err    error
}

// OK reports whether the command finished with exit 0.
func (r Result) OK() bool { return r.Err == nil && r.Code == 0 }

// Message is what to show a person for a failed command. The command writes
// its diagnostic to stderr; a problem record is the fallback, then the exit.
func (r Result) Message() string {
	if text := strings.TrimSpace(r.Stderr); text != "" {
		return text
	}
	for _, line := range strings.Split(r.Stdout, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var p struct {
			Kind    string `json:"kind"`
			Rule    string `json:"rule"`
			Message string `json:"message"`
		}
		if err := json.Unmarshal([]byte(line), &p); err == nil && p.Kind == "problem" {
			if p.Rule != "" {
				return p.Rule + ": " + p.Message
			}
			return p.Message
		}
	}
	if r.Err != nil {
		return r.Err.Error()
	}
	return fmt.Sprintf("exited %d", r.Code)
}

// Client runs the inventory command as a child process. File is passed as
// the global --file value when it is set; an empty one means the command's
// own default and $ASSETLIST_FILE.
type Client struct {
	Bin  string
	File string
	Env  []string
}

// Run runs one inventory command and captures both streams.
func (c Client) Run(ctx context.Context, args []string) Result {
	bin := c.Bin
	if bin == "" {
		bin = "assetlist"
	}
	full := append([]string(nil), args...)
	if c.File != "" {
		full = append([]string{"--file", c.File}, full...)
	}
	cmd := exec.CommandContext(ctx, bin, full...)
	if c.Env != nil {
		cmd.Env = c.Env
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		var exit *exec.ExitError
		if ok := asExitError(err, &exit); ok {
			code = exit.ExitCode()
		} else {
			code = -1
		}
	}
	return Result{Args: full, Stdout: stdout.String(), Stderr: stderr.String(), Code: code, Err: err}
}

func asExitError(err error, target **exec.ExitError) bool {
	for err != nil {
		if e, ok := err.(*exec.ExitError); ok {
			*target = e
			return true
		}
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}

// Load reads every record the views need through the public commands. A base
// read failure names the command and leaves the caller's old data in place. A
// problem record printed alongside good output becomes a warning. The report
// read is different: its failure and warnings are kept on Data for Report.
func (c Client) Load(ctx context.Context) (Data, []string, error) {
	return loadWith(c, ctx, SummaryOptions{})
}

// decodeLines reads one JSON object per line into into, a pointer to a slice.
// Problem records are returned as warnings rather than decoded as records.
func decodeLines(text string, into any) ([]string, error) {
	var warnings []string
	scanner := bufio.NewScanner(strings.NewReader(text))
	scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	line := 0
	for scanner.Scan() {
		line++
		raw := strings.TrimSpace(scanner.Text())
		if raw == "" {
			continue
		}
		var head struct {
			Kind    string `json:"kind"`
			Rule    string `json:"rule"`
			Message string `json:"message"`
		}
		if err := json.Unmarshal([]byte(raw), &head); err != nil {
			return warnings, fmt.Errorf("line %d is not a record: %v", line, err)
		}
		if head.Kind == "problem" {
			if head.Rule != "" {
				warnings = append(warnings, head.Rule+": "+head.Message)
			} else {
				warnings = append(warnings, head.Message)
			}
			continue
		}
		if err := appendLine(into, []byte(raw)); err != nil {
			return warnings, fmt.Errorf("line %d: %v", line, err)
		}
	}
	if err := scanner.Err(); err != nil {
		return warnings, err
	}
	return warnings, nil
}

// appendLine decodes one record into the slice pointer. Every kind the TUI
// reads must carry the schema version it knows; a consumer must not decode a
// newer shape as if it were this one.
func appendLine(into any, raw []byte) error {
	switch target := into.(type) {
	case *[]*Component:
		var item Component
		if err := json.Unmarshal(raw, &item); err != nil {
			return err
		}
		// `component get` also prints the shared observation records the
		// component is related to. The TUI does not present that evidence;
		// skip it rather than refusing the whole read.
		if item.Kind == "observation" {
			return checkRecordVersion(item.Kind, item.SchemaVersion)
		}
		if item.Kind != "inventory-component" {
			return fmt.Errorf("%q is not an inventory-component", item.Kind)
		}
		if err := checkRecordVersion(item.Kind, item.SchemaVersion); err != nil {
			return err
		}
		if item.ViewVersion != 1 {
			return fmt.Errorf("component get view version %d is not known to this version", item.ViewVersion)
		}
		*target = append(*target, &item)
	case *[]*Asset:
		var item Asset
		if err := json.Unmarshal(raw, &item); err != nil {
			return err
		}
		if item.Kind != "inventory-asset" {
			return fmt.Errorf("%q is not an inventory-asset", item.Kind)
		}
		if err := checkRecordVersion(item.Kind, item.SchemaVersion); err != nil {
			return err
		}
		*target = append(*target, &item)
	case *[]*Service:
		var item Service
		if err := json.Unmarshal(raw, &item); err != nil {
			return err
		}
		if item.Kind != "inventory-service" {
			return fmt.Errorf("%q is not an inventory-service", item.Kind)
		}
		if err := checkRecordVersion(item.Kind, item.SchemaVersion); err != nil {
			return err
		}
		*target = append(*target, &item)
	case *[]*Observation:
		var item Observation
		if err := json.Unmarshal(raw, &item); err != nil {
			return err
		}
		if item.Kind != "inventory-observation" {
			return fmt.Errorf("%q is not an inventory-observation", item.Kind)
		}
		if err := checkRecordVersion(item.Kind, item.SchemaVersion); err != nil {
			return err
		}
		*target = append(*target, &item)
	case *[]*Scan:
		var item Scan
		if err := json.Unmarshal(raw, &item); err != nil {
			return err
		}
		if item.Kind != "inventory-scan" {
			return fmt.Errorf("%q is not an inventory-scan", item.Kind)
		}
		if err := checkRecordVersion(item.Kind, item.SchemaVersion); err != nil {
			return err
		}
		*target = append(*target, &item)
	case *[]*SummaryRow:
		var item SummaryRow
		if err := json.Unmarshal(raw, &item); err != nil {
			return err
		}
		if item.Kind != "inventory-summary" {
			return fmt.Errorf("%q is not an inventory-summary", item.Kind)
		}
		if err := checkRecordVersion(item.Kind, item.SchemaVersion); err != nil {
			return err
		}
		*target = append(*target, &item)
	default:
		return fmt.Errorf("cannot decode into %T", into)
	}
	return nil
}

// checkRecordVersion applies the shared rule that an absent schema version is
// 1 and any other version is refused. The TUI knows one stored shape.
func checkRecordVersion(kind string, version int) error {
	if version == 0 {
		version = 1
	}
	if version != SchemaVersion {
		return fmt.Errorf("%s schema version %d is not known to this version", kind, version)
	}
	return nil
}

// BinFromEnv names the inventory binary the TUI should call. The extension
// host sets ASSETLIST_BIN to the absolute executable that dispatched us; a
// standalone run falls back to the name inventory, which ResolveBin finds on
// PATH.
func BinFromEnv(getenv func(string) string) string {
	if bin := strings.TrimSpace(getenv("ASSETLIST_BIN")); bin != "" {
		return bin
	}
	return "assetlist"
}

// ResolveBin finds the inventory command once at startup and turns it into an
// absolute executable path. Go refuses to run an executable found through a
// relative PATH entry (exec.ErrDot), so the TUI resolves that path here instead
// of passing a bare name to every command. The name may be a path as well as a
// name on PATH; an empty name means inventory.
func ResolveBin(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "assetlist"
	}
	path := name
	if !strings.ContainsRune(name, filepath.Separator) {
		found, err := exec.LookPath(name)
		if err != nil && !errors.Is(err, exec.ErrDot) {
			if errors.Is(err, exec.ErrNotFound) {
				return "", fmt.Errorf("%s: not found on PATH", name)
			}
			return "", fmt.Errorf("%s: %w", name, err)
		}
		if found == "" {
			return "", fmt.Errorf("%s: not found on PATH", name)
		}
		// ErrDot still returns the path it found; making it absolute below
		// is what lets a relative PATH entry work.
		path = found
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	real, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", fmt.Errorf("%s: %w", absolute, err)
	}
	info, err := os.Stat(real)
	if err != nil {
		return "", fmt.Errorf("%s: %w", real, err)
	}
	if !info.Mode().IsRegular() || info.Mode()&0o111 == 0 {
		return "", fmt.Errorf("%s is not executable", real)
	}
	return real, nil
}

// DefaultFile is the inventory a standalone TUI starts on, matching the
// command.
func DefaultFile(getenv func(string) string) string {
	if path := strings.TrimSpace(getenv("ASSETLIST_FILE")); path != "" {
		return path
	}
	return "assetlist.jsonl"
}

// ResolveFile picks the inventory for this run. An explicit --file wins over
// $ASSETLIST_FILE, which wins over the command's own default. The host also
// forwards its global --file as an explicit flag, so the host value beats the
// environment unless the TUI command repeats --file.
func ResolveFile(explicit string, getenv func(string) string) string {
	if path := strings.TrimSpace(explicit); path != "" {
		return path
	}
	return DefaultFile(getenv)
}
