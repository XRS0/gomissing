package main

import (
	"encoding/json"
	"go/build"
	"io"
)

type configuration struct {
	Target string   `json:"target"`
	Cgo    bool     `json:"cgo"`
	Tags   []string `json:"tags"`
}

func configOf(ctx build.Context) configuration {
	return configuration{Target: ctx.GOOS + "/" + ctx.GOARCH, Cgo: ctx.CgoEnabled, Tags: append([]string{}, ctx.BuildTags...)}
}

type counts struct {
	configuration
	Ordinary   int `json:"ordinary"`
	Selected   int `json:"selected"`
	Unresolved int `json:"unresolved"`
}

func (s selection) counts() counts {
	return counts{s.config, s.ordinary, s.selected, s.uncertain}
}

type decision struct {
	Status string `json:"status"`
	Reason string `json:"reason"`
}

type fileReport struct {
	Name    string    `json:"name"`
	Before  decision  `json:"before"`
	After   *decision `json:"after,omitempty"`
	Changed *bool     `json:"changed,omitempty"`
}

type selectionReport struct {
	Schema      string       `json:"schema"`
	Demo        bool         `json:"demo"`
	Before      counts       `json:"before"`
	After       *counts      `json:"after,omitempty"`
	Changed     *int         `json:"changed,omitempty"`
	ChangedOnly bool         `json:"changed_only"`
	Files       []fileReport `json:"files"`
}

func writeJSON(out io.Writer, demo bool, base selection, diff *comparison) error {
	doc := selectionReport{Schema: "gomissing/v1", Demo: demo, Before: base.counts(), Files: []fileReport{}}
	if diff == nil {
		for _, r := range base.rows {
			doc.Files = append(doc.Files, fileReport{Name: safe(r.name), Before: decision{r.status, safe(r.reason)}})
		}
	} else {
		after := diff.after.counts()
		doc.After = &after
		doc.Changed = &diff.changed
		doc.ChangedOnly = diff.onlyChanges
		for _, r := range diff.rows {
			changed := r.changed()
			doc.Files = append(doc.Files, fileReport{
				Name: safe(r.before.name), Before: decision{r.before.status, safe(r.before.reason)},
				After: &decision{r.after.status, safe(r.after.reason)}, Changed: &changed,
			})
		}
	}
	return json.NewEncoder(out).Encode(doc)
}
