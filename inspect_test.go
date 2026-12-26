package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInspect(t *testing.T) {
	ctx, err := makeContext("linux/arm64", "0", "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct{ name, src, status, hint string }{
		{"cache_arm.go", "package x", "excluded", "selects arm,"},
		{"cache_arm64.go", "package x", "selected", "matches"},
		{"linux.go", "package x", "selected", "matches"},
		{"driver_windows.go", "package x", "excluded", "filename"},
		{"driver.go", "package x\nimport \"C\"", "excluded", "requires cgo"},
		{"stub.go", "//go:build !cgo && unix && sqlite\n\npackage x", "selected", "matches"},
		{"blocked.go", "//go:build sqlite && enterprise\n\npackage x", "excluded", "unsatisfied: enterprise"},
		{"cpu.go", "//go:build arm64.v8.2\n\npackage x", "unknown", "arm64.v8.2"},
		{"legacy.go", "// +build windows\n\npackage x", "excluded", "// +build windows"},
		{"not_an_import.go", "package x\n// import \"C\"", "selected", "matches"},
		{"broken.go", "//go:build foo &&\n\npackage x", "invalid", ""},
		{"empty.go", "", "invalid", ""},
		{"x_test.go", "package x", "test only", "regular"},
		{"_x.go", "package x", "ignored", "name"},
		{".x.go", "package x", "ignored", "name"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := inspect(ctx, c.name, []byte(c.src))
			if got.status != c.status || !strings.Contains(got.reason, c.hint) {
				t.Fatalf("got %+v, want %s containing %q", got, c.status, c.hint)
			}
		})
	}
}

func TestCgoAndCrossTarget(t *testing.T) {
	for _, c := range []struct{ cgo, status string }{{"0", "excluded"}, {"1", "selected"}} {
		ctx, err := makeContext("linux/arm64", c.cgo, "")
		if err != nil {
			t.Fatal(err)
		}
		row := inspect(ctx, "native.go", []byte("package driver\nimport (\n \"C\"\n)"))
		if row.status != c.status {
			t.Errorf("%+v with cgo=%s", row, c.cgo)
		}
	}
}

func TestUsageAndDemo(t *testing.T) {
	for _, args := range [][]string{{"-target", "linux"}, {"-target", "linux/notreal"}, {"-tags", "a,,b"}, {"-cgo", "2"}, {"--demo", "."}} {
		if rc := run(args, io.Discard, io.Discard); rc != 2 {
			t.Errorf("%v returned %d", args, rc)
		}
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--demo"}, "0/3"},
		{[]string{"--demo", "-cgo=1", "-tags", "sqlite,enterprise"}, "2/3"},
		{[]string{"--demo", "-target", "linux/arm"}, "1/3"},
	} {
		var buf bytes.Buffer
		if code := run(tc.args, &buf, io.Discard); code != 0 || !strings.Contains(buf.String(), tc.want+" ordinary files selected") {
			t.Errorf("status %d: %s", code, buf.String())
		}
	}
}

func TestDirectoryExitStatus(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	inspectExit := func(want int) {
		t.Helper()
		var out bytes.Buffer
		got := run([]string{"-target", "linux/amd64", dir}, &out, &out)
		if got != want {
			t.Fatalf("want %d got %d: %s", want, got, out.String())
		}
	}
	write("demo_test.go", "package demo")
	write("demo_windows.go", "package demo")
	inspectExit(1)
	write("demo_linux.go", "package demo")
	inspectExit(0)
	write("broken.go", "this is not Go")
	inspectExit(2)
}

func TestSelectionForms(t *testing.T) {
	ctx, err := makeContext("linux/arm64", "0", "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	var rows []row
	for name, src := range demoFiles {
		rows = append(rows, inspect(ctx, name, []byte(src)))
	}
	selection := summarize(ctx, rows)
	report := selection.web(true)
	if !report.Demo || len(report.Rows) != 4 || report.Rows[0][0] != "cache_arm.go" || report.Rows[1][1] != "excluded" {
		t.Fatalf("unexpected report %+v", report)
	}
	if report.Summary != "0/3 ordinary files selected" {
		t.Fatal(report.Summary)
	}
	t.Setenv("TERM", "xterm-256color")
	var out bytes.Buffer
	if err := selection.render(&out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "\x1b") || !strings.Contains(out.String(), report.Summary) {
		t.Fatalf("unexpected redirected output: %q", out.String())
	}
}
