// Package httpx holds small HTTP helpers shared by handlers.
package httpx

import (
	"encoding/json"
	"errors"
	"net/http"
)

// WriteJSON writes v as a JSON response with the given status.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// WriteError writes the error envelope from the API contract:
// {"error": {"code": "...", "message": "..."}}.
func WriteError(w http.ResponseWriter, status int, code, message string) {
	WriteJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}

// WriteErrorDetails is WriteError with a "details" object.
func WriteErrorDetails(w http.ResponseWriter, status int, code, message string, details any) {
	WriteJSON(w, status, map[string]any{"error": map[string]any{"code": code, "message": message, "details": details}})
}

// DecodeJSON reads a JSON body of at most maxBytes into v. On failure it writes a 413
// or 400 error response and returns false.
func DecodeJSON(w http.ResponseWriter, r *http.Request, maxBytes int64, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			WriteError(w, http.StatusRequestEntityTooLarge, "CONTENT_TOO_LARGE", "request body too large")
		} else {
			WriteError(w, http.StatusBadRequest, "REQUEST_INVALID", "malformed JSON body")
		}
		return false
	}
	return true
}
