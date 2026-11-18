package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/ezjones/tyson-loop/internal/board"
)

// BoardMover moves a board item to a Status; *board.Poller implements it.
type BoardMover interface {
	Move(ctx context.Context, board, itemID, status string) (board.Item, error)
}

// moveLog writes the one line per move to the hub's stderr.
var moveLog = func(format string, args ...any) { fmt.Fprintf(os.Stderr, format+"\n", args...) }

func moveErr(w http.ResponseWriter, code int, msg string) {
	writeJSONStatus(w, code, map[string]string{"err": msg})
}

type moveReq struct {
	Board  string `json:"board"`
	Item   string `json:"item"`
	Status string `json:"status"`
	Force  bool   `json:"force"`
}

func serveMove(w http.ResponseWriter, r *http.Request, src Source, bd BoardSource, bm BoardMover, rn RepoNamer) {
	source := writeSource(w, r)
	if source == "" {
		return
	}
	var req moveReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		moveErr(w, http.StatusBadRequest, "bad body")
		return
	}
	snap := bd.Snapshot()
	var info *board.BoardInfo
	for i := range snap.Boards {
		if snap.Boards[i].Key == req.Board {
			info = &snap.Boards[i]
		}
	}
	if info == nil {
		moveErr(w, http.StatusBadRequest, "unknown board")
		return
	}
	known := false
	for _, s := range info.Statuses {
		known = known || s == req.Status
	}
	if !known {
		moveErr(w, http.StatusBadRequest, "unknown status")
		return
	}
	var it *board.Item
	for i := range snap.Items {
		if snap.Items[i].Board == req.Board && snap.Items[i].ID == req.Item {
			it = &snap.Items[i]
		}
	}
	if it == nil {
		moveErr(w, http.StatusNotFound, "unknown item")
		return
	}
	if !req.Force && rn != nil {
		if name := liveLoopOn(r.Context(), src, rn, *it); name != "" {
			writeJSONStatus(w, http.StatusConflict, map[string]string{
				"err": "loop " + name + " is on this item", "loop": name})
			return
		}
	}
	got, err := bm.Move(r.Context(), req.Board, req.Item, req.Status)
	switch {
	case errors.Is(err, board.ErrUnknownBoard), errors.Is(err, board.ErrUnknownStatus):
		moveErr(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, board.ErrUnknownItem):
		moveErr(w, http.StatusNotFound, err.Error())
	case err != nil:
		moveErr(w, http.StatusBadGateway, err.Error())
	default:
		moveLog("tyson: board move %s board=%s item=%s #%d %s → %s source=%s",
			time.Now().Format(time.RFC3339), req.Board, req.Item, it.Number, it.Status, req.Status, source)
		writeJSON(w, got)
	}
}

// liveLoopOn returns "repo · scope" of a running, waiting or needs-you loop
// whose item is it (the loop's "<repo dir>#<n>" resolved to owner/name through
// rn), or "".
func liveLoopOn(ctx context.Context, src Source, rn RepoNamer, it board.Item) string {
	for _, l := range src.Snapshot() {
		switch l.State {
		case "running", "waiting", "needs-you":
		default:
			continue
		}
		dir, num, ok := strings.Cut(l.Item, "#")
		if !ok {
			continue
		}
		if n, err := strconv.Atoi(num); err != nil || n != it.Number {
			continue
		}
		if slug, ok := rn.Slug(ctx, dir); ok && strings.EqualFold(slug, it.Repo) {
			return l.Repo + " · " + l.Scope
		}
	}
	return ""
}
