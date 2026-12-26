// Command gomissing explains Go source selection without compiling a package.
package main

import (
	"flag"
	"fmt"
	"go/build"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"text/tabwriter"
	"unicode"
)

const usage = `gomissing — explain why Go skips a source file

Usage:
  gomissing [flags] [directory]
  gomissing -target linux/arm64 -cgo=0 -tags sqlite ./driver
  gomissing --demo [-cgo=1]

  -target OS/ARCH   default: current Go build context
  -cgo 0|1          default: host setting, off for cross targets
  -tags A,B         add comma-separated build tags
  --demo            inspect built-in fixtures, no project needed
  --html            write a standalone HTML report to stdout

Exit: 0 selected sources or demo, 1 no selected sources, 2 error.
`

// Limit cross-target explanations to a documented set. This list is not
// used to implement the filename matching rules.
var targets = map[string]string{
	"linux":   "386 amd64 arm arm64 loong64 mips mipsle mips64 mips64le ppc64 ppc64le riscv64 s390x",
	"darwin":  "amd64 arm64",
	"windows": "386 amd64 arm arm64",
	"freebsd": "386 amd64 arm arm64 riscv64",
	"js":      "wasm", "wasip1": "wasm",
}

func knownTarget(system, arch string) bool {
	if system == build.Default.GOOS && arch == build.Default.GOARCH {
		return true
	}
	for _, a := range strings.Fields(targets[system]) {
		if a == arch {
			return true
		}
	}
	return false
}

func makeContext(target, cgo, tags string) (build.Context, error) {
	ctx := build.Default
	if target != "" {
		system, arch, ok := strings.Cut(target, "/")
		if !ok || !knownTarget(system, arch) {
			return ctx, fmt.Errorf("unsupported target %q (expected OS/ARCH)", target)
		}
		if system != ctx.GOOS || arch != ctx.GOARCH {
			ctx.CgoEnabled = false
		}
		ctx.GOOS, ctx.GOARCH = system, arch
	}
	switch cgo {
	case "0":
		ctx.CgoEnabled = false
	case "1":
		ctx.CgoEnabled = true
	case "":
	default:
		return ctx, fmt.Errorf("-cgo must be 0 or 1")
	}
	// Retain the toolchain's experiments without projecting host CPU levels
	// onto a different target.
	ctx.ToolTags = nil
	for _, tag := range build.Default.ToolTags {
		if strings.HasPrefix(tag, "goexperiment.") {
			ctx.ToolTags = append(ctx.ToolTags, tag)
		}
	}
	ctx.BuildTags = nil
	if tags != "" {
		for _, tag := range strings.Split(tags, ",") {
			if tag == "" || strings.IndexFunc(tag, func(r rune) bool {
				return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '.'
			}) >= 0 {
				return ctx, fmt.Errorf("invalid tag %q", tag)
			}
			ctx.BuildTags = append(ctx.BuildTags, tag)
		}
	}
	return ctx, nil
}

var demoFiles = map[string]string{
	"cache_arm.go":  "package driver\n",
	"native.go":     "package driver\nimport \"C\"\n",
	"store.go":      "//go:build sqlite && enterprise\n\npackage driver\n",
	"store_test.go": "package driver\n",
}

func readSource(path string) ([]byte, error) {
	const limit = 4 << 20
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if len(b) > limit {
		return nil, fmt.Errorf("%q exceeds 4 MiB", path)
	}
	return b, nil
}

func inspectDir(ctx build.Context, dir string) ([]row, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var rows []row
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			rows = append(rows, row{name, "unknown", "non-regular file or symlink"})
			continue
		}
		data, err := readSource(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		rows = append(rows, inspect(ctx, name, data))
	}
	return rows, nil
}

type selection struct {
	context                       string
	rows                          []row
	selected, ordinary, uncertain int
}

func summarize(ctx build.Context, rows []row) selection {
	tags := strings.Join(ctx.BuildTags, ",")
	if tags == "" {
		tags = "none"
	}
	cgo := "off"
	if ctx.CgoEnabled {
		cgo = "on"
	}
	s := selection{
		context: fmt.Sprintf("%s/%s  ·  cgo %s  ·  tags %s", ctx.GOOS, ctx.GOARCH, cgo, tags),
		rows:    rows,
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].name < rows[j].name })
	for _, r := range rows {
		switch r.status {
		case "selected":
			s.selected++
		case "unknown", "invalid":
			s.uncertain++
		}
		if r.status != "test only" && r.status != "ignored" {
			s.ordinary++
		}
	}
	return s
}

func (s selection) summary() string {
	summary := fmt.Sprintf("%d/%d ordinary files selected", s.selected, s.ordinary)
	if s.uncertain != 0 {
		summary += fmt.Sprintf("  ·  %d unresolved", s.uncertain)
	}
	return summary
}

func (s selection) web(demo bool) webReport {
	report := webReport{
		Tool: "gomissing", Title: "Build selection", Context: s.context, Summary: s.summary(), Demo: demo,
		Columns: []string{"File", "Status", "Reason"},
	}
	for _, r := range s.rows {
		report.Rows = append(report.Rows, []string{safe(r.name), r.status, safe(r.reason)})
	}
	return report
}

func (s selection) render(out io.Writer) error {
	style := terminalStyle(out)
	if _, err := fmt.Fprintf(out, "%sgomissing%s  %s\n\n%s", style.bold, style.reset, s.context, style.gray); err != nil {
		return err
	}
	// Keep the escape codes out of measured columns.
	w := tabwriter.NewWriter(out, 0, 0, 3, ' ', 0)
	fmt.Fprintln(w, "FILE\tSTATUS\tREASON"+style.reset)
	for _, r := range s.rows {
		fmt.Fprintf(w, "%s\t%s\t%s\n", safe(r.name), r.status, safe(r.reason))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	_, err := fmt.Fprintf(out, "\n%s%s%s\n", style.bold, s.summary(), style.reset)
	return err
}

func run(args []string, out, errOut io.Writer) int {
	flags := flag.NewFlagSet("gomissing", flag.ContinueOnError)
	flags.SetOutput(errOut)
	flags.Usage = func() { fmt.Fprint(errOut, usage) }
	target := flags.String("target", "", "target platform")
	cgo := flags.String("cgo", "", "enable or disable cgo")
	tags := flags.String("tags", "", "build tag list")
	html := flags.Bool("html", false, "write a standalone HTML report to stdout")
	demo := flags.Bool("demo", false, "use synthetic sources")
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if flags.NArg() > 1 || (*demo && flags.NArg() != 0) {
		flags.Usage()
		return 2
	}
	if *demo {
		if *target == "" {
			*target = "linux/arm64"
		}
		if *cgo == "" {
			*cgo = "0"
		}
		if *tags == "" {
			*tags = "sqlite"
		}
	}
	fail := func(err error) int { fmt.Fprintln(errOut, "gomissing:", safe(err.Error())); return 2 }
	ctx, err := makeContext(*target, *cgo, *tags)
	if err != nil {
		return fail(err)
	}
	var rows []row
	if *demo {
		for name, src := range demoFiles {
			rows = append(rows, inspect(ctx, name, []byte(src)))
		}
	} else {
		dir := "."
		if flags.NArg() == 1 {
			dir = flags.Arg(0)
		}
		rows, err = inspectDir(ctx, dir)
		if err != nil {
			return fail(err)
		}
	}
	result := summarize(ctx, rows)
	if *html {
		err = writeHTML(out, result.web(*demo))
	} else {
		err = result.render(out)
	}
	if err != nil {
		return fail(err)
	}
	if result.uncertain != 0 {
		return 2
	}
	if result.selected == 0 && !*demo {
		return 1
	}
	return 0
}

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }
