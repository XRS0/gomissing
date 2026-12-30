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
  gomissing --demo --compare linux/arm --compare-cgo=1 --changed

  -target OS/ARCH   default: current Go build context
  -cgo 0|1          default: host setting, off for cross targets
  -tags A,B         add comma-separated build tags
  --demo            inspect built-in fixtures, no project needed
  --compare OS/ARCH   compare another target using the same file contents
  --compare-tags A,B  replace baseline tags on the second side only
  --compare-cgo 0|1   replace baseline cgo on the second side only
  --changed           show only rows whose status or reason changed
  --html              write a standalone HTML report to stdout
  --json              write one JSON report (exclusive with --html)

Exit: 0 selected sources or demo, 1 no selected sources, 2 error.
In a comparison, selection is evaluated on the second side.
Unresolved rows on either side take precedence.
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

// Read each regular source file only once, then pass the same bytes to
// every target. This avoids a second directory walk or an in-memory tree.
func scan(dir string, demo bool, contexts []build.Context) ([]selection, error) {
	rows := make([][]row, len(contexts))
	add := func(name string, data []byte, regular bool) {
		for i, ctx := range contexts {
			r := row{name, "unknown", "non-regular file or symlink"}
			if regular {
				r = inspect(ctx, name, data)
			}
			rows[i] = append(rows[i], r)
		}
	}
	if demo {
		for name, src := range demoFiles {
			add(name, []byte(src), true)
		}
	} else {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return nil, err
		}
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
				add(name, nil, false)
				continue
			}
			data, err := readSource(filepath.Join(dir, name))
			if err != nil {
				return nil, err
			}
			add(name, data, true)
		}
	}
	selections := make([]selection, len(contexts))
	for i, ctx := range contexts {
		selections[i] = summarize(ctx, rows[i])
	}
	return selections, nil
}

type selection struct {
	config                        configuration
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
		config:  configOf(ctx),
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
	return renderTable(out, s.context, s.summary(), []string{"FILE", "STATUS", "REASON"}, func(yield func(...string)) {
		for _, r := range s.rows {
			yield(safe(r.name), safe(r.status), safe(r.reason))
		}
	})
}

// Keep the control sequences outside the measured columns.
func renderTable(out io.Writer, context, summary string, columns []string, each func(func(...string))) error {
	style := terminalStyle(out)
	if _, err := fmt.Fprintf(out, "%sgomissing%s  %s\n\n%s", style.bold, style.reset, context, style.gray); err != nil {
		return err
	}
	w := tabwriter.NewWriter(out, 0, 0, 3, ' ', 0)
	fmt.Fprintln(w, strings.Join(columns, "\t")+style.reset)
	each(func(cells ...string) { fmt.Fprintln(w, strings.Join(cells, "\t")) })
	if err := w.Flush(); err != nil {
		return err
	}
	_, err := fmt.Fprintf(out, "\n%s%s%s\n", style.bold, summary, style.reset)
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
	machine := flags.Bool("json", false, "write a structured JSON report")
	compare := flags.String("compare", "", "second OS/ARCH")
	compareTags := flags.String("compare-tags", "", "second build tag list")
	compareCgo := flags.String("compare-cgo", "", "second cgo setting")
	changed := flags.Bool("changed", false, "hide unchanged rows")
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
	provided := make(map[string]bool)
	flags.Visit(func(f *flag.Flag) { provided[f.Name] = true })
	if *demo {
		if *target == "" {
			*target = "linux/arm64"
		}
		if *cgo == "" {
			*cgo = "0"
		}
		if !provided["tags"] {
			*tags = "sqlite"
		}
	}
	fail := func(err error) int { fmt.Fprintln(errOut, "gomissing:", safe(err.Error())); return 2 }
	if *html && *machine {
		return fail(fmt.Errorf("--json and --html require separate invocations"))
	}
	if provided["compare"] && *compare == "" {
		return fail(fmt.Errorf("--compare needs OS/ARCH"))
	}
	if provided["compare-cgo"] && *compareCgo == "" {
		return fail(fmt.Errorf("--compare-cgo needs 0 or 1"))
	}
	comparing := provided["compare"] || provided["compare-tags"] || provided["compare-cgo"]
	if *changed && !comparing {
		return fail(fmt.Errorf("--changed requires a comparison"))
	}
	ctx, err := makeContext(*target, *cgo, *tags)
	if err != nil {
		return fail(err)
	}
	contexts := []build.Context{ctx}
	if comparing {
		// Inherit resolved values, even when comparing a host with a cross
		// target. A target-only change should isolate one variable.
		if !provided["compare"] {
			*compare = ctx.GOOS + "/" + ctx.GOARCH
		}
		if !provided["compare-tags"] {
			*compareTags = *tags
		}
		if !provided["compare-cgo"] {
			*compareCgo = "0"
			if ctx.CgoEnabled {
				*compareCgo = "1"
			}
		}
		second, err := makeContext(*compare, *compareCgo, *compareTags)
		if err != nil {
			return fail(err)
		}
		contexts = append(contexts, second)
	}
	dir := "."
	if flags.NArg() == 1 {
		dir = flags.Arg(0)
	}
	results, err := scan(dir, *demo, contexts)
	if err != nil {
		return fail(err)
	}
	var diff *comparison
	if comparing {
		diff = compareSelections(results[0], results[1], *changed)
	}
	switch {
	case *machine:
		err = writeJSON(out, *demo, results[0], diff)
	case diff != nil && *html:
		err = writeHTML(out, diff.web(*demo))
	case diff != nil:
		err = diff.render(out)
	case *html:
		err = writeHTML(out, results[0].web(*demo))
	default:
		err = results[0].render(out)
	}
	if err != nil {
		return fail(err)
	}
	for _, s := range results {
		if s.uncertain != 0 {
			return 2
		}
	}
	if results[len(results)-1].selected == 0 && !*demo {
		return 1
	}
	return 0
}

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }
