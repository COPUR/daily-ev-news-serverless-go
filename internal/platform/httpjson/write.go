package httpjson

import (
	"encoding/json"
	"net/http"
)

// Write answers status with payload encoded as one JSON document, or with no
// body when payload is nil. Every answer carries the same three headers: the
// content type, no-store, because every answer is scoped to one principal and
// one tenant and no cache may keep it, and nosniff, so a browser never
// reinterprets a JSON body as something it would execute.
//
// An encoding failure is returned rather than logged, so the caller logs it
// through Cause with its own message; the status line has already been sent
// by then, and the client sees a truncated body.
func Write(w http.ResponseWriter, status int, payload any) error {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	if payload == nil {
		return nil
	}
	return json.NewEncoder(w).Encode(payload)
}
