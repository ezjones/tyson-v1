// Package top is `tyson top`: the full-screen terminal dashboard. It is a
// hub client; it only reads the hub through internal/cli.
package top

import (
	"context"

	tea "charm.land/bubbletea/v2"
	"github.com/ezjones/tyson-loop/internal/cli"
	"github.com/ezjones/tyson-loop/internal/model"
)

// Options configure the dashboard. Task 4 adds fields.
type Options struct{}

// Health is /api/health.
type Health struct {
	OK      bool   `json:"ok"`
	Repos   int    `json:"repos"`
	Loops   int    `json:"loops"`
	Up      string `json:"up"`
	Tailnet string `json:"tailnet"`
}

// Detail is /api/loops/{id}.
type Detail struct {
	model.Loop
	Issue struct {
		Title string `json:"title"`
	} `json:"issue"`
	Feed [][4]string `json:"feed"`
}

type (
	loopsMsg []model.Loop
	loopMsg  struct {
		ID   string
		Loop *model.Loop
	}
	stepMsg struct {
		ID    string
		Steps []model.Step
	}
	logMsg        cli.Entry
	logsMsg       []cli.Entry
	detailMsg     Detail
	healthMsg     Health
	hubDownMsg    struct{ err error }
	retryMsg      struct{}
	followDoneMsg struct{ err error }
)

// Model is the Bubble Tea model.
type Model struct {
	c        cli.Client
	loops    []model.Loop
	selected string
	detailID string
	detail   *Detail
	entries  []cli.Entry
	view     string
	state    string
	repo     string
	query    string
	width    int
	height   int
	errLine  string
	health   Health
	cancel   context.CancelFunc
}

// New returns the model.
func New(c cli.Client, o Options) Model { return Model{c: c, view: "list"} }

func (m Model) Init() tea.Cmd                           { return nil }
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) { return m, nil }
func (m Model) View() tea.View                          { return tea.NewView("") }
