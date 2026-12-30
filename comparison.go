package main

import (
	"fmt"
	"io"
)

type delta struct {
	before, after row
}

func (d delta) changed() bool {
	return d.before.status != d.after.status || d.before.reason != d.after.reason
}

func (d delta) cells() []string {
	// Keep the reason for a previously blocked source visible when the
	// new target admits it. Either state may involve an unknown constraint.
	reason := d.after.reason
	if d.before.reason != d.after.reason && d.before.status != "selected" {
		if d.after.status == "selected" && d.before.status == "excluded" {
			reason = "Before · " + d.before.reason
		} else {
			reason = d.before.reason + " → " + d.after.reason
		}
	}
	return []string{safe(d.before.name), d.before.status, d.after.status, safe(reason)}
}

type comparison struct {
	before, after selection
	rows          []delta
	changed       int
	onlyChanges   bool
}

func compareSelections(before, after selection, onlyChanges bool) *comparison {
	// Both sides originate in scan's single file loop, sorted by name.
	diff := &comparison{before: before, after: after, onlyChanges: onlyChanges}
	for i, first := range before.rows {
		change := delta{first, after.rows[i]}
		if change.changed() {
			diff.changed++
		} else if onlyChanges {
			continue
		}
		diff.rows = append(diff.rows, change)
	}
	return diff
}

func (d *comparison) summary() string {
	s := fmt.Sprintf("%d/%d → %d/%d selected  ·  %d changed", d.before.selected, d.before.ordinary, d.after.selected, d.after.ordinary, d.changed)
	if d.before.uncertain > 0 || d.after.uncertain > 0 {
		s += fmt.Sprintf("  ·  %d → %d unresolved", d.before.uncertain, d.after.uncertain)
	}
	return s
}

func (d *comparison) web(demo bool) webReport {
	report := webReport{Tool: "gomissing", Title: "Build comparison", Demo: demo,
		Context: d.before.context + "\n→  " + d.after.context, Summary: d.summary(),
		Columns: []string{"File", "Before", "After", "Reason"}}
	for _, r := range d.rows {
		report.Rows = append(report.Rows, r.cells())
	}
	return report
}

func (d *comparison) render(out io.Writer) error {
	context := d.before.context + "\n        →  " + d.after.context
	return renderTable(out, context, d.summary(), []string{"FILE", "BEFORE", "AFTER", "REASON"}, func(yield func(...string)) {
		for _, r := range d.rows {
			yield(r.cells()...)
		}
	})
}
