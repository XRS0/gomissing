package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func demoReport(t *testing.T, flags ...string) selectionReport {
	t.Helper()
	var out, errOut bytes.Buffer
	args := append([]string{"--demo", "--json"}, flags...)
	if rc := run(args, &out, &errOut); rc != 0 {
		t.Fatal(rc, errOut.String())
	}
	var doc selectionReport
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestCompareOneVariable(t *testing.T) {
	d := demoReport(t, "--compare-cgo=1", "--changed")
	if d.Schema != "gomissing/v1" || d.After == nil || d.Before.Selected != 0 || d.After.Selected != 1 || !d.After.Cgo || d.After.Target != "linux/arm64" || strings.Join(d.After.Tags, ",") != "sqlite" {
		t.Fatalf("%+v", d)
	}
	if !d.ChangedOnly || d.Changed == nil || *d.Changed != 1 || len(d.Files) != 1 {
		t.Fatal(d)
	}
	f := d.Files[0]
	if f.Name != "native.go" || f.Before.Status != "excluded" || f.After == nil || f.After.Status != "selected" || f.Changed == nil || !*f.Changed {
		t.Fatal(f)
	}
}

func TestCompareAllSettings(t *testing.T) {
	d := demoReport(t, "--compare", "linux/arm", "--compare-tags", "sqlite,enterprise", "--compare-cgo=1")
	if d.Before.Selected != 0 || d.After == nil || d.After.Selected != 3 || d.Changed == nil || *d.Changed != 3 || len(d.Files) != 4 {
		t.Fatal(d)
	}
	if last := d.Files[3]; last.Name != "store_test.go" || last.Changed == nil || *last.Changed {
		t.Fatal(last)
	}
	stripped := demoReport(t, "--compare-tags=")
	if len(stripped.After.Tags) != 0 || *stripped.Changed != 1 {
		t.Fatal(stripped)
	}
	none := demoReport(t, "--compare", "linux/arm64", "--changed")
	if none.Files == nil || len(none.Files) != 0 || *none.Changed != 0 {
		t.Fatal(none)
	}
	baseline := demoReport(t)
	if baseline.After != nil || baseline.Changed != nil || baseline.Files[0].Changed != nil || baseline.Files[0].After != nil {
		t.Fatal(baseline)
	}
}

func TestCompareExitUsesSecondTarget(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main_linux.go"), []byte("package fixture\n"), 0644); err != nil {
		t.Fatal(err)
	}
	compare := func(before, after string, want int) {
		t.Helper()
		var out bytes.Buffer
		rc := run([]string{"--target", before, "--compare", after, "--json", dir}, &out, io.Discard)
		if rc != want || !json.Valid(out.Bytes()) {
			t.Fatal(rc, out.String())
		}
	}
	compare("linux/amd64", "windows/amd64", 1)
	compare("windows/amd64", "linux/amd64", 0)
	if err := os.WriteFile(filepath.Join(dir, "invalid_windows.go"), []byte("not a package"), 0644); err != nil {
		t.Fatal(err)
	}
	compare("windows/amd64", "linux/amd64", 2)
}

func TestCompareHTMLAndInvalidFlags(t *testing.T) {
	var page bytes.Buffer
	if rc := run([]string{"--demo", "--compare", "linux/arm", "--changed", "--html"}, &page, io.Discard); rc != 0 || !strings.Contains(page.String(), "cache_arm.go") || strings.Contains(page.String(), "store_test.go") {
		t.Fatal("unexpected report contents")
	}
	for _, flags := range [][]string{{"--demo", "--json", "--html"}, {"--demo", "--compare="}, {"--demo", "--compare", "bad"}, {"--demo", "--compare-tags", "abc,,def"}, {"--demo", "--compare-cgo=2"}, {"--demo", "--changed"}} {
		var out bytes.Buffer
		if rc := run(flags, &out, io.Discard); rc != 2 || out.Len() != 0 {
			t.Fatal(flags, rc)
		}
	}
}
