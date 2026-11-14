package web

import (
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

func TestPageJSNoInnerHTML(t *testing.T) {
	b, err := os.ReadFile("page.js")
	if err != nil {
		t.Fatal(err)
	}
	js := string(b)
	for _, bad := range []string{"innerHTML", "outerHTML", "insertAdjacentHTML", "document.write", "eval(", "new Function"} {
		if strings.Contains(js, bad) {
			t.Errorf("page.js uses %s", bad)
		}
	}
	for _, want := range []string{"textContent", "/api/events", "/api/loops/", "encodeURIComponent", "?step=", "2000"} {
		if !strings.Contains(js, want) {
			t.Errorf("page.js lacks %q", want)
		}
	}
}

func TestPageJSServedAndLinked(t *testing.T) {
	h := Handler(&fakeSrc{loops: loopsFixture()})
	code, js, hdr := fetch(t, h, "/static/page.js")
	if code != 200 || !strings.Contains(hdr.Get("Content-Type"), "javascript") || js == "" {
		t.Fatalf("page.js: %d %q", code, hdr.Get("Content-Type"))
	}
	_, body, _ := fetch(t, h, "/")
	if !regexp.MustCompile(`<script\s+[^>]*src="/static/page\.js"`).MatchString(body) {
		t.Error("page.html has no script tag with src=/static/page.js")
	}
}

func TestPageJSSyntax(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	if out, err := exec.Command(node, "--check", "page.js").CombinedOutput(); err != nil {
		t.Fatalf("node --check: %v\n%s", err, out)
	}
}
