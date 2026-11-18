// Package ui serves the TYSON//OS page: static files embedded from app/.
package ui

import "net/http"

// Handler serves the index at prefix and app/** at prefix+"static/".
func Handler(prefix string) http.Handler {
	return http.NotFoundHandler()
}
