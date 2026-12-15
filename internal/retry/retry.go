// Package retry repeats an UpCloud API call while the API reports a busy state.
package retry

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Error codes that mean the server or storage is busy.
// shortcut: callers fix timeouts at 10 and 2 minutes, add a timeouts block if users need longer.
const (
	ServerStateIllegal  = "SERVER_STATE_ILLEGAL"
	StorageStateIllegal = "STORAGE_STATE_ILLEGAL"
	StorageAttached     = "STORAGE_ATTACHED"
)

// On calls fn until the response has no error code equal to code, ctx ends, or timeout passes.
// interval sets the wait between calls. A transport error ends the retry at once.
// codeOf returns the API error code of a response.
// When the timeout passes, On returns the last response, so the caller reports its error.
func On[T any](ctx context.Context, code string, timeout, interval time.Duration, fn func(context.Context) (T, error), codeOf func(T) string) (T, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		res, err := fn(ctx)
		if err != nil || codeOf(res) != code {
			return res, err
		}
		select {
		case <-ctx.Done():
			return res, nil
		case <-time.After(interval):
		}
	}
}

type errorResponse struct {
	Error errorDetail `json:"error"`
	Type  string      `json:"type"`
}

type errorDetail struct {
	Code string `json:"code"`
}

// ErrorCode returns the API error code of a response with the given status and body, or "" when it has none.
// It reads error.code or the fragment of a problem type URL.
func ErrorCode(status int, body []byte) string {
	if status < http.StatusMultipleChoices {
		return ""
	}
	var e errorResponse
	if json.Unmarshal(body, &e) != nil {
		return ""
	}
	if e.Error.Code != "" {
		return e.Error.Code
	}
	u, err := url.Parse(e.Type)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return e.Type
	}
	return strings.TrimPrefix(u.Fragment, "ERROR_")
}
