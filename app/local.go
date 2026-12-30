package app

import (
	"errors"
	"net/http"
)

// LocalOnly protects a local address from other websites that are open in a
// browser.
func LocalOnly(address string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != address {
			fail(w, http.StatusForbidden, errors.New("wrong host"))
			return
		}
		origin := r.Header.Get("Origin")
		if origin == "null" && r.Header.Get("Sec-Fetch-Site") == "same-origin" {
			// WebKit on Linux does not name the origin for the H5P editor. Pages
			// cannot set the other header.
			origin = ""
		}
		if origin != "" && origin != "http://"+address {
			fail(w, http.StatusForbidden, errors.New("wrong origin"))
			return
		}
		next.ServeHTTP(w, r)
	})
}
