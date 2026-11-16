package cli

import (
	"context"
	"fmt"
	"io"
	"runtime"
	"strconv"
)

// WebOpts configures Web.
type WebOpts struct {
	// Print only prints the URLs; the opener never runs.
	Print bool
	// Opener is the argv prefix that opens a URL (see Opener); nil means none
	// was found.
	Opener []string
	// Start runs Opener plus the URL and waits for it (injected in tests).
	Start func(argv []string) error
}

// Opener returns the argv prefix that opens a URL: under WSL rundll32's
// FileProtocolHandler (explorer.exe opens File Explorer for a URL with a
// query or %-escapes), open on macOS, xdg-open otherwise.
func Opener(env func(string) string, exists func(string) bool) []string {
	if env("WSL_DISTRO_NAME") != "" || exists("/proc/sys/fs/binfmt_misc/WSLInterop") {
		return []string{"rundll32.exe", "url.dll,FileProtocolHandler"}
	}
	if runtime.GOOS == "darwin" {
		return []string{"open"}
	}
	return []string{"xdg-open"}
}

// Web prints the hub page URLs and, unless o.Print, opens the local one. It
// returns the exit code.
func (c Client) Web(ctx context.Context, stdout, stderr io.Writer, o WebOpts) int {
	var h struct {
		Tailnet string `json:"tailnet"`
		Port    int    `json:"port"`
	}
	if err := c.GetJSON(ctx, "/api/health", &h); err != nil {
		if _, down := err.(downError); down {
			fmt.Fprintln(stderr, "tyson: hub not running; start it with: systemctl --user start tyson-hub")
		} else {
			fmt.Fprintf(stderr, "tyson: %v\n", err)
		}
		return 1
	}
	port := h.Port
	if port == 0 {
		port = 7433
	}
	ps := strconv.Itoa(port)
	local := "http://127.0.0.1:" + ps + "/"
	fmt.Fprintf(stdout, "local:   %s\n", local)
	if h.Tailnet != "" {
		fmt.Fprintf(stdout, "tailnet: http://%s:%s/\n", h.Tailnet, ps)
	}
	if o.Print {
		return 0
	}
	if len(o.Opener) == 0 {
		fmt.Fprintf(stdout, "open it yourself: %s\n", local)
		return 0
	}
	argv := append(append([]string{}, o.Opener...), local)
	if err := o.Start(argv); err != nil {
		fmt.Fprintf(stderr, "tyson: %s: %v\n", o.Opener[0], err)
		return 1
	}
	fmt.Fprintf(stdout, "opened %s in the browser\n", local)
	return 0
}
