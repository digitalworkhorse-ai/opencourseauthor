package app

// What the settings offer besides the exercise.

import (
	"errors"
	"net/http"
)

// about says what this program can do. The settings only offer that.
func (s *Server) about(w http.ResponseWriter, r *http.Request) {
	reply(w, map[string]any{
		"version":   s.Version,
		"updates":   s.CheckForUpdates != nil,
		"protocol":  s.ProtocolFolder() != "",
		"protocols": s.ShowProtocols != nil,
	})
}

func (s *Server) checkForUpdates(w http.ResponseWriter, r *http.Request) {
	if s.CheckForUpdates == nil {
		fail(w, http.StatusNotImplemented, errors.New("this program does not update itself"))
		return
	}
	s.CheckForUpdates()
	reply(w, map[string]any{})
}

func (s *Server) showProtocols(w http.ResponseWriter, r *http.Request) {
	if s.ShowProtocols == nil {
		fail(w, http.StatusNotImplemented, errors.New("the protocols cannot be shown here"))
		return
	}
	if err := s.ShowProtocols(); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, map[string]any{})
}
