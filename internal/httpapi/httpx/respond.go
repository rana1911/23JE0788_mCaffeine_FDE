package httpx

import (
	"encoding/json"
	"log/slog"
	"net/http"
)

// HandlerFunc is an http.HandlerFunc that returns an error. Returned errors
// are rendered by WriteError, so handlers never format error responses
// themselves.
type HandlerFunc func(w http.ResponseWriter, r *http.Request) error

func (h HandlerFunc) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if err := h(w, r); err != nil {
		WriteError(w, r, err)
	}
}

type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code      string            `json:"code"`
	Message   string            `json:"message"`
	Fields    map[string]string `json:"fields,omitempty"`
	RequestID string            `json:"request_id,omitempty"`
}

// WriteError is the central error handler. It logs the full error server-side
// and sends the client only the safe code/message plus the request ID.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	e := AsError(err)
	log := Logger(r.Context())
	if e.Status >= 500 {
		log.Error("request failed", slog.Int("status", e.Status), slog.String("code", e.Code), slog.Any("error", err))
	} else if e.Err != nil {
		log.Warn("request rejected", slog.Int("status", e.Status), slog.String("code", e.Code), slog.Any("error", e.Err))
	}
	WriteJSON(w, r, e.Status, errorBody{Error: errorDetail{
		Code:      e.Code,
		Message:   e.Message,
		Fields:    e.Fields,
		RequestID: RequestID(r.Context()),
	}})
}

// WriteJSON writes v as JSON with the given status.
func WriteJSON(w http.ResponseWriter, r *http.Request, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		Logger(r.Context()).Warn("write json response", slog.Any("error", err))
	}
}
