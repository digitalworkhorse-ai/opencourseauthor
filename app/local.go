package app

import (
	"errors"
	"net/http"
)

// LocalOnly protects the development server from other websites that are open
// in the same browser.
func LocalOnly(address string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != address {
			fail(w, http.StatusForbidden, errors.New("wrong host"))
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+address {
			fail(w, http.StatusForbidden, errors.New("wrong origin"))
			return
		}
		next.ServeHTTP(w, r)
	})
}
