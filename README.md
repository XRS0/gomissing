![Go source files sorted by build constraints](assets/cover.webp)

# gomissing

Why did Go skip every file in this directory? **gomissing** shows the file that needs cgo, the suffix that selects the wrong CPU architecture and the missing build tag in one table.

![Changing the target settings makes two previously excluded files eligible](assets/demo.gif)

[Open the interactive report](https://xrs0.github.io/gomissing/) · [Download binaries](https://github.com/XRS0/gomissing/releases/latest)

## Install

[Download a release binary](https://github.com/XRS0/gomissing/releases/latest) or install with Go 1.23 or later.

```sh
go install github.com/XRS0/gomissing@v0.2.0
gomissing --demo
```

From a source checkout, use `go build -o gomissing .` and `./gomissing --demo`.

## Offline report

```sh
gomissing --demo --html > demo.html
gomissing --html -target linux/arm64 ./driver > report.html
```

Open the file in a browser. Press `/` to filter rows, switch between the table and text, or save the visible results. The report embeds its own styles, scripts and [fonts](assets/FONTS.txt). It runs offline without a local server.

Filter by `excluded` to isolate the files that need attention. Try `-cgo=1 -tags sqlite,enterprise` in the demo to change the selection.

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
| 0 | At least one ordinary file selected, or successful demo/help |
| 1 | No ordinary file selected |
| 2 | Invalid input, a read error or unresolved source selection |
