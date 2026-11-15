// Package model holds the API types. Their JSON names are the mockup's
// (herdr/desktop/mods/tyson-loops/data.js). Times are epoch milliseconds.
package model

import (
	"encoding/json"
	"time"
)

// Stage is what the loop is doing right now.
type Stage struct {
	Icon    string `json:"icon"`
	Who     string `json:"who"`
	Doing   string `json:"doing"`
	Working bool   `json:"working"`
}

// Step is one row of a loop's step list. End is ok, sidelined, waits, live,
// cut or blocked.
type Step struct {
	N    int     `json:"n"`
	Item string  `json:"item"`
	What string  `json:"what"`
	End  string  `json:"end"`
	Why  string  `json:"why,omitempty"`
	Mins int     `json:"mins"`
	Cost float64 `json:"cost"`
}

// Loop is one loop. State is running, needs-you, waiting, done, stopped or
// crashed.
type Loop struct {
	ID       string    `json:"id"`
	LoopID   string    `json:"loopId,omitempty"` // the runner's loop id (tyson start), when there is one
	Repo     string    `json:"repo"`
	Host     string    `json:"host,omitempty"`
	Scope    string    `json:"scope"`
	State    string    `json:"state"`
	Item     string    `json:"item"`
	Title    string    `json:"title"`
	Phase    string    `json:"phase"`
	Ask      string    `json:"ask,omitempty"`
	Wait     string    `json:"wait,omitempty"`
	Note     string    `json:"note,omitempty"`
	Step     int       `json:"step"`
	Since    int64     `json:"since"`
	Run      string    `json:"run"`
	Up       string    `json:"up"`
	Started  int64     `json:"started,omitempty"`
	Cost     float64   `json:"cost"`
	Restarts int       `json:"restarts"`
	Family   string    `json:"family,omitempty"`
	Runner   string    `json:"runner,omitempty"` // hc or tmux; empty means hc or a loop tyson did not start
	Stage    *Stage    `json:"stage,omitempty"`
	Progress *Progress `json:"progress,omitempty"`
	Steps    []Step    `json:"steps"`
}

// Progress is how far a plan has got: Done of Total task issues closed.
type Progress struct {
	Plan  string `json:"plan"`
	Done  int    `json:"done"`
	Total int    `json:"total"`
}

// Agent is one worker inside a step. State is working, done, failed, queued
// or waiting; Kind is "process" for gate, compare and build rows.
type Agent struct {
	Who   string  `json:"who"`
	Model string  `json:"model"`
	State string  `json:"state"`
	Doing string  `json:"doing"`
	Mins  int     `json:"mins"`
	Cost  float64 `json:"cost"`
	Tools int     `json:"tools"`
	Under string  `json:"under,omitempty"`
	Kind  string  `json:"kind,omitempty"`
}

// FeedLine marshals as [time "HH:MM:SS" local, who, kind, text].
type FeedLine struct {
	Time time.Time
	Who  string
	Kind string
	Text string
}

// MarshalJSON writes the four-element array.
func (f FeedLine) MarshalJSON() ([]byte, error) {
	return json.Marshal([4]string{f.Time.Local().Format("15:04:05"), f.Who, f.Kind, f.Text})
}

// LogEntry is one row of the Log view: a marker (started or a step end) or a
// transcript line.
type LogEntry struct {
	At     int64
	Loop   string
	Repo   string
	Scope  string
	Step   int
	Marker string
	Who    string
	Kind   string
	Text   string
	Item   string
	What   string
	Desc   string
	Why    string
	Mins   int
	Cost   float64
}

// MarshalJSON gives every end marker both mins and cost, even when zero, and
// leaves them off started markers and transcript lines.
func (e LogEntry) MarshalJSON() ([]byte, error) {
	type out struct {
		At     int64    `json:"at"`
		Loop   string   `json:"loop"`
		Repo   string   `json:"repo"`
		Scope  string   `json:"scope"`
		Step   int      `json:"step"`
		Marker string   `json:"marker,omitempty"`
		Who    string   `json:"who,omitempty"`
		Kind   string   `json:"kind,omitempty"`
		Text   string   `json:"text,omitempty"`
		Item   string   `json:"item,omitempty"`
		What   string   `json:"what,omitempty"`
		Desc   string   `json:"desc,omitempty"`
		Why    string   `json:"why,omitempty"`
		Mins   *int     `json:"mins,omitempty"`
		Cost   *float64 `json:"cost,omitempty"`
	}
	o := out{e.At, e.Loop, e.Repo, e.Scope, e.Step, e.Marker, e.Who, e.Kind, e.Text, e.Item, e.What, e.Desc, e.Why, nil, nil}
	if e.Marker != "" && e.Marker != "started" {
		o.Mins, o.Cost = &e.Mins, &e.Cost
	}
	return json.Marshal(o)
}

// Criterion is one acceptance bullet; it marshals as [done, text].
type Criterion struct {
	Done bool
	Text string
}

// MarshalJSON writes [bool, text].
func (c Criterion) MarshalJSON() ([]byte, error) {
	return json.Marshal([2]any{c.Done, c.Text})
}

// Last is the issue's last comment; it marshals as [when, who, text], with
// null for each empty part.
type Last struct {
	When, Who, Text string
}

// MarshalJSON writes [when, who, text] or [null,null,null].
func (l Last) MarshalJSON() ([]byte, error) {
	p := func(s string) *string {
		if s == "" {
			return nil
		}
		return &s
	}
	return json.Marshal([3]*string{p(l.When), p(l.Who), p(l.Text)})
}

// Issue is the summary of the issue a loop works on.
type Issue struct {
	Ref    string      `json:"ref"`
	Title  string      `json:"title"`
	URL    string      `json:"url"`
	Status string      `json:"status"`
	Labels []string    `json:"labels"`
	Plan   string      `json:"plan"`
	Accept []Criterion `json:"accept"`
	Last   Last        `json:"last"`
	Desc   string      `json:"desc"`
}

// MarshalJSON sends empty lists as [], never null.
func (i Issue) MarshalJSON() ([]byte, error) {
	type plain Issue
	if i.Labels == nil {
		i.Labels = []string{}
	}
	if i.Accept == nil {
		i.Accept = []Criterion{}
	}
	return json.Marshal(plain(i))
}

// LoopDetail is a Loop plus the shown step's issue, agents and feed.
type LoopDetail struct {
	Loop
	Issue  Issue      `json:"issue"`
	Agents []Agent    `json:"agents"`
	Feed   []FeedLine `json:"feed"`
	StepN  int        `json:"stepN"`
}
