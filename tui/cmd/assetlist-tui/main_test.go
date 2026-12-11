package main

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestDescribeAnswersTheExtensionProtocol(t *testing.T) {
	var out bytes.Buffer
	if err := describeTo(&out); err != nil {
		t.Fatal(err)
	}
	if bytes.Count(out.Bytes(), []byte{'\n'}) != 1 {
		t.Fatalf("describe is not one line: %q", out.String())
	}
	var d struct {
		Summary  string `json:"summary"`
		Usage    string `json:"usage"`
		Version  string `json:"version"`
		Requires struct {
			SchemaVersions map[string]struct {
				Min int `json:"min"`
				Max int `json:"max"`
			} `json:"schema_versions"`
		} `json:"requires"`
	}
	if err := json.Unmarshal(out.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	if d.Summary == "" || d.Usage == "" || d.Version == "" {
		t.Fatalf("describe = %#v", d)
	}
	for _, kind := range []string{"inventory-asset", "inventory-component", "inventory-service", "inventory-observation", "inventory-assessment", "inventory-scan", "inventory-summary"} {
		rangeOf, ok := d.Requires.SchemaVersions[kind]
		if !ok || rangeOf.Min != 1 || rangeOf.Max != 1 {
			t.Errorf("%s requirement = %#v, %v", kind, rangeOf, ok)
		}
	}
}

func TestDescribeArguments(t *testing.T) {
	if !has([]string{"--describe"}, "--describe") {
		t.Fatal("--describe was not found")
	}
	if has([]string{"--", "--describe"}, "--describe") {
		t.Fatal("--describe after -- should be a positional argument")
	}
	if envOr("ASSETLIST_TEST_UNSET", "fallback") != "fallback" {
		t.Fatal("envOr fallback")
	}
}
