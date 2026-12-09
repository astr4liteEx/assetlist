package tui

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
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
// own default and $INVENTORY_FILE.
type Client struct {
	Bin  string
	File string
	Env  []string
}

// Run runs one inventory command and captures both streams.
func (c Client) Run(ctx context.Context, args []string) Result {
	bin := c.Bin
	if bin == "" {
		bin = "inventory"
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

// Load reads every record the views need. Each part is a public inventory
// command; a failure names the command and leaves the caller's old data in
// place. A problem record printed alongside good output becomes a warning.
func (c Client) Load(ctx context.Context) (Data, []string, error) {
	var data Data
	var warnings []string
	steps := []struct {
		args []string
		into any
	}{
		{[]string{"component", "get"}, &data.Components},
		{[]string{"asset", "get"}, &data.Assets},
		{[]string{"list", "--kind", "inventory-service"}, &data.Services},
		{[]string{"list", "--kind", "inventory-observation"}, &data.Observations},
	}
	for _, step := range steps {
		result := c.Run(ctx, step.args)
		if !result.OK() {
			return data, warnings, fmt.Errorf("%s: %s", strings.Join(step.args, " "), result.Message())
		}
		more, err := decodeLines(result.Stdout, step.into)
		warnings = append(warnings, more...)
		if err != nil {
			return data, warnings, fmt.Errorf("%s: %v", strings.Join(step.args, " "), err)
		}
	}
	data.Index()
	return data, warnings, nil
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

// appendLine decodes one record into the slice pointer.
func appendLine(into any, raw []byte) error {
	switch target := into.(type) {
	case *[]*Component:
		var item Component
		if err := json.Unmarshal(raw, &item); err != nil {
			return err
		}
		if item.Kind != "inventory-component" {
			return fmt.Errorf("%q is not an inventory-component", item.Kind)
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
		*target = append(*target, &item)
	case *[]*Service:
		var item Service
		if err := json.Unmarshal(raw, &item); err != nil {
			return err
		}
		if item.Kind != "inventory-service" {
			return fmt.Errorf("%q is not an inventory-service", item.Kind)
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
		*target = append(*target, &item)
	default:
		return fmt.Errorf("cannot decode into %T", into)
	}
	return nil
}

// BinFromEnv is the inventory binary the TUI should call. The extension host
// sets INVENTORY_BIN to the executable that dispatched us; a standalone run
// falls back to PATH.
func BinFromEnv(getenv func(string) string) string {
	if bin := strings.TrimSpace(getenv("INVENTORY_BIN")); bin != "" {
		return bin
	}
	if bin, err := exec.LookPath("inventory"); err == nil {
		return bin
	}
	return "inventory"
}

// DefaultFile is the inventory a standalone TUI starts on, matching the
// command.
func DefaultFile(getenv func(string) string) string {
	if path := strings.TrimSpace(getenv("INVENTORY_FILE")); path != "" {
		return path
	}
	return "inventory.jsonl"
}
