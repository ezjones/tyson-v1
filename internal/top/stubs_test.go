package top

import (
	tea "charm.land/bubbletea/v2"
	"github.com/ezjones/tyson-v1/internal/cli"
)

func clientStub() cli.Client { return cli.Client{Sock: "/nonexistent"} }

func sizeMsg(w, h int) tea.WindowSizeMsg { return tea.WindowSizeMsg{Width: w, Height: h} }
