[![gomissing — An astronaut aligns a missing engine module between two sections of a spacecraft](assets/cover.webp)](https://xrs0.github.io/gomissing/)

<h3 align="center">Why did Go skip that file?</h3>

<p align="center"><strong><a href="https://xrs0.github.io/gomissing/">Open report</a></strong> &nbsp; · &nbsp; <a href="https://github.com/XRS0/gomissing/releases/download/v0.3.0/gomissing.html">Offline HTML</a> &nbsp; · &nbsp; <a href="#install">Install</a> &nbsp; · &nbsp; <a href="examples/comparison.json">Sample JSON</a> &nbsp; · &nbsp; <a href="https://github.com/XRS0/gomissing/releases/tag/v0.3.0">Binaries v0.3.0</a></p>

Compare two Go build configurations in one table. See which file names, build tags and cgo settings change the selection before you start a build.

[![Switching to ARM, enabling cgo and adding two tags changes the selected file count from zero to three.](assets/terminal.gif)](https://xrs0.github.io/gomissing/)

## Install

[Download a release binary](https://github.com/XRS0/gomissing/releases/latest) or install with Go 1.23 or later.

```sh
go install github.com/XRS0/gomissing@v0.3.0
gomissing --demo --compare linux/arm --compare-cgo=1 --compare-tags sqlite,enterprise
```

From a source checkout, use `go build -o gomissing .` and `./gomissing --demo`.

## Compare two builds

A package works on a laptop and disappears in CI. Start with one variable. This command shows the files affected by disabling cgo on Linux.

```sh
gomissing -target linux/amd64 -cgo=1 --compare-cgo=0 --changed ./driver
```

For a complete example, change the architecture, cgo setting and tags together.

```sh
gomissing --demo --compare linux/arm --compare-cgo=1 --compare-tags sqlite,enterprise
```

| File | Before | After | What changed |
| --- | --- | --- | --- |
| `cache_arm.go` | excluded | selected | The suffix now matches 32-bit ARM |
| `native.go` | excluded | selected | cgo allows the import of `"C"` |
| `store.go` | excluded | selected | Both tags in `sqlite && enterprise` are present |
| `store_test.go` | test only | test only | Test sources stay outside the regular build |

Each file is read once and evaluated under both configurations. Any `--compare*` flag starts a comparison. The second side inherits each setting you leave out, including the effective cgo setting when the target changes. Use `--compare-cgo=0` to model a cross-build without cgo.

`--changed` keeps rows whose status **or reason** differs. For example, removing `sqlite` with `--compare-tags=` changes the explanation for `store.go` even though the file remains excluded. The totals still cover the entire directory.

## Use JSON in CI

```sh
gomissing --demo --json --compare linux/arm --compare-cgo=1 \
  --compare-tags sqlite,enterprise > comparison.json
jq -r '.files[] | select(.before.status != "selected" and .after.status == "selected") | .name' comparison.json
```

This prints `cache_arm.go`, `native.go` and `store.go`. See the [complete JSON report](examples/comparison.json).

- `schema` is `gomissing/v1`. The `before` object records target, cgo, tags and totals. Each entry in `files` has a name and a `before` decision with `status` and `reason`.
- Comparisons add `after` and `changed` to the report and to each file. The top-level `changed` counts affected files. The per-file value is a boolean. `changed_only` records whether unchanged rows were filtered.
- Use `--json` and `--html` separately. Both retain the exit codes below. Capture the exit code before piping the result to another program if your CI relies on it.

## Offline report

```sh
gomissing --demo --html --compare linux/arm --compare-cgo=1 --compare-tags sqlite,enterprise > demo.html
gomissing --html -target linux/arm64 ./driver > report.html
```

Open the file in a browser. Press `/` to filter rows, switch between the table and text, or save the visible results. The report embeds its own styles, scripts and [fonts](assets/FONTS.txt). It runs offline without a local server.

Filter by `excluded` to find skipped files. Search for `cache_arm.go` to isolate the effect of the architecture change.

The usual exit codes still apply. A finding can produce a complete report and a nonzero exit code. Review the contents before sharing. Terminal emphasis on macOS and Linux respects `NO_COLOR` and is disabled when output is redirected.

[![Interactive report with a searchable table](assets/report.png)](https://xrs0.github.io/gomissing/)

## Read a build constraint

The built-in example uses four in-memory files and requires no project on disk.

```text
gomissing  linux/arm64  ·  cgo off  ·  tags sqlite

FILE            STATUS      REASON
cache_arm.go    excluded    filename selects arm, target is arm64
native.go       excluded    import "C" requires cgo
store.go        excluded    unsatisfied: enterprise
store_test.go   test only   excluded from regular builds

0/3 ordinary files selected
```

Try the same package with cgo and a second build tag.

```sh
gomissing --demo -cgo=1 -tags sqlite,enterprise
```

Now two files qualify. The filename `cache_arm.go` still selects 32-bit ARM. Switch the demo to `-target linux/arm` to see that row change.

## Use it in a project

```sh
gomissing
gomissing -target linux/arm64 -cgo=0 -tags sqlite ./driver
gomissing -target windows/amd64 ./internal/platform
```

Put flags before the directory. The tool reads one directory without compiling packages, running the Go command or loading dependencies.

| Option | Default | Behavior |
| --- | --- | --- |
| `-target OS/ARCH` | Go build context | Selects a platform for filename and tag matching |
| `-cgo 0` or `-cgo 1` | Host setting, off for cross targets | Controls the cgo tag and files importing C |
| `-tags A,B` | None | Adds comma-separated build tags |
| `--compare OS/ARCH` | First target | Changes only the platform on the second side |
| `--compare-cgo 0` or `1` | First cgo setting | Changes cgo on the second side |
| `--compare-tags A,B` | First tag list | Replaces the second tag list. Use `--compare-tags=` to clear it |
| `--changed` | Off | Hides unchanged rows during comparison |
| `--demo` | Off | Uses the sample with linux/arm64, cgo off and sqlite, unless overridden |

The host target is always accepted. Cross-target presets cover Linux, macOS, Windows, FreeBSD, js/wasm and wasip1/wasm. The supported pairs are listed in [main.go](main.go).

## What the result means

**Selected** means the file passes the selection rules modeled here. The package can still fail to compile. Enabling cgo in a report does not install a cross-compiler.

- [go/build.Context.MatchFile](https://pkg.go.dev/go/build#Context.MatchFile) evaluates file names and build expressions. To isolate filename rules, gomissing also asks the matcher about a source file with the same name and no tags.
- For a rejected `//go:build` expression, the report lists unsatisfied terms. If an older constraint cannot be explained precisely, the report shows the source condition when available.
- Source parsing stops after imports. Test files and names starting with a dot or underscore are listed separately from ordinary files. The tool reports the first applicable exclusion.
- The release tags come from the toolchain used to build gomissing. It does not emulate other Go releases, inspect GOFLAGS, evaluate build overlays or model CPU feature levels. Modern expressions using architecture feature tags are marked unresolved.
- Only regular source files up to 4 MiB each are read. Symlinks and special files are reported as unresolved. There is no recursive traversal.

| Exit | Meaning |
| --- | --- |
| 0 | At least one ordinary file selected in the final configuration, or successful demo/help |
| 1 | No ordinary file selected in the final configuration, even with unchanged rows hidden |
| 2 | Invalid input, an I/O error or unresolved source selection on either side |
