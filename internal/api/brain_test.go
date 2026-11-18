package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ezjones/tyson-loop/internal/commits"
	"github.com/ezjones/tyson-loop/internal/monitor"
)

type fakeBrain struct{}

func (fakeBrain) Commits(context.Context) []commits.RepoDays {
	return []commits.RepoDays{{Repo: "shimmer", Days: []commits.Day{{Day: "2026-11-17", N: 3}}}}
}

func (fakeBrain) Spend() monitor.SpendResult {
	return monitor.SpendResult{Days: 7, Repos: []monitor.SpendRepo{{Repo: "shimmer", Days: []monitor.SpendDay{{Day: "2026-11-17", Cost: 1.5}}}}}
}

type nilBrain struct{}

func (nilBrain) Commits(context.Context) []commits.RepoDays { return nil }
func (nilBrain) Spend() monitor.SpendResult                 { return monitor.SpendResult{} }

func brainServer(t *testing.T, br BrainSource) *httptest.Server {
	t.Helper()
	hs := NewHostSet()
	srv := httptest.NewServer(HandlerWithBrain(&fakeSrc{}, nil, nil, nil, nil, nil, br, hs))
	t.Cleanup(srv.Close)
	hs.Allow(strings.TrimPrefix(srv.URL, "http://"))
	return srv
}

func TestBrainShape(t *testing.T) {
	srv := brainServer(t, fakeBrain{})
	raw, _ := io.ReadAll(get(t, srv.URL+"/api/brain", "").Body)
	var b struct {
		Commits struct {
			Days  int
			Repos []struct {
				Repo string
				Days []struct {
					Day string
					N   int
				}
			}
		}
		Spend struct {
			Days  int
			Repos []struct {
				Repo string
				Days []struct {
					Day  string
					Cost float64
				}
			}
		}
	}
	if err := json.Unmarshal(raw, &b); err != nil {
		t.Fatalf("%v: %s", err, raw)
	}
	if b.Commits.Days != 30 || b.Spend.Days != 7 {
		t.Fatalf("%s", raw)
	}
	if len(b.Commits.Repos) != 1 || b.Commits.Repos[0].Days[0].N != 3 || b.Spend.Repos[0].Days[0].Cost != 1.5 {
		t.Fatalf("%s", raw)
	}
}

func TestBrainEmptyIsArraysNotNull(t *testing.T) {
	for name, br := range map[string]BrainSource{"nil source": nil, "empty source": nilBrain{}} {
		srv := brainServer(t, br)
		raw, _ := io.ReadAll(get(t, srv.URL+"/api/brain", "").Body)
		s := string(raw)
		if strings.Contains(s, "null") || strings.Count(s, `"repos":[]`) != 2 || !strings.Contains(s, `"days":30`) || !strings.Contains(s, `"days":7`) {
			t.Fatalf("%s: %s", name, s)
		}
	}
}

func TestBrainIsGetOnly(t *testing.T) {
	srv := brainServer(t, fakeBrain{})
	req, _ := http.NewRequest("POST", srv.URL+"/api/brain", strings.NewReader("{}"))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode == 200 {
		t.Fatal("POST /api/brain answered 200")
	}
}
