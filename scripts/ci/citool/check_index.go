package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

// diagnosticsIndexDoc mirrors the sheytan-ci-diagnostics/1 schema fields
// the retired Python self-test asserted.
type diagnosticsIndexDoc struct {
	Schema   string `json:"schema"`
	Job      string `json:"job"`
	CacheHit string `json:"cache_hit"`
	Gates    []struct {
		Command string `json:"command"`
		Status  string `json:"status"`
	} `json:"gates"`
	Logs []struct {
		Name   string `json:"name"`
		Bytes  int64  `json:"bytes"`
		SHA256 string `json:"sha256"`
	} `json:"logs"`
}

// logInventory is one indexed log file's validated fields.
type logInventory struct {
	name   string
	bytes  int64
	sha256 string
}

func runCheckDiagnosticsIndex(args []string, stdout io.Writer) int {
	fs := flag.NewFlagSet("check-diagnostics-index", flag.ContinueOnError)
	job := fs.String("job", "", "expected diagnostics-index job name")
	cacheHit := fs.String("cache-hit", "", "expected diagnostics-index cache_hit value")
	var expectGates []string
	var expectLogs []string
	fs.Func("expect-gate", "expected gate as 'COMMAND=STATUS' (repeatable)", func(s string) error {
		expectGates = append(expectGates, s)
		return nil
	})
	fs.Func("expect-log", "expected log file name (repeatable; presence + bytes>0 + 64-char sha256 enforced)", func(s string) error {
		expectLogs = append(expectLogs, s)
		return nil
	})
	fs.SetOutput(os.Stderr)
	if err := fs.Parse(args); err != nil {
		return 64
	}
	rest := fs.Args()
	if len(rest) != 1 || *job == "" {
		fmt.Fprintln(os.Stderr, "usage: citool check-diagnostics-index [--job NAME] [--cache-hit VALUE] [--expect-gate CMD=STATUS]... [--expect-log NAME]... FILE")
		return 64
	}
	path := rest[0]

	fail := func(reason string) int {
		fmt.Fprintf(stdout, "::error::diagnostics-index self-test: %s\n", reason)
		return 1
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		return fail(fmt.Sprintf("cannot read index %s: %v", path, err))
	}
	var doc diagnosticsIndexDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return fail(fmt.Sprintf("index is not valid JSON: %v", err))
	}
	if doc.Schema != "sheytan-ci-diagnostics/1" {
		return fail(fmt.Sprintf("schema = %q, want %q", doc.Schema, "sheytan-ci-diagnostics/1"))
	}
	if doc.Job != *job {
		return fail(fmt.Sprintf("job = %q, want %q", doc.Job, *job))
	}
	if doc.CacheHit != *cacheHit {
		return fail(fmt.Sprintf("cache_hit = %q, want %q", doc.CacheHit, *cacheHit))
	}

	gates := make(map[string]string, len(doc.Gates))
	for _, g := range doc.Gates {
		gates[g.Command] = g.Status
	}
	for _, expect := range expectGates {
		eq := strings.LastIndex(expect, "=")
		if eq <= 0 {
			return fail(fmt.Sprintf("--expect-gate %q is not COMMAND=STATUS", expect))
		}
		cmd, want := expect[:eq], expect[eq+1:]
		got, ok := gates[cmd]
		if !ok {
			return fail(fmt.Sprintf("gate %q missing from index", cmd))
		}
		if got != want {
			return fail(fmt.Sprintf("gate %q status = %q, want %q", cmd, got, want))
		}
	}

	byName := make(map[string]logInventory, len(doc.Logs))
	for _, l := range doc.Logs {
		byName[l.Name] = logInventory{name: l.Name, bytes: l.Bytes, sha256: l.SHA256}
	}
	for _, name := range expectLogs {
		entry, ok := byName[name]
		if !ok {
			return fail(fmt.Sprintf("log %q missing from index inventory", name))
		}
		if entry.bytes <= 0 {
			return fail(fmt.Sprintf("log %q has bytes=%d, want > 0", name, entry.bytes))
		}
		if len(entry.sha256) != 64 {
			return fail(fmt.Sprintf("log %q sha256 length = %d, want 64", name, len(entry.sha256)))
		}
	}

	fmt.Fprintln(stdout, "diagnostics-index self-test: JSON schema, gate statuses, log inventory OK")
	return 0
}
