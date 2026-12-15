package containerregistry

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"time"
)

var (
	busyRetryInterval = 5 * time.Second  //nolint:gochecknoglobals // shortened in tests
	busyRetryTimeout  = 10 * time.Minute //nolint:gochecknoglobals // shortened in tests
)

type statusCoder interface {
	StatusCode() int
}

func retryBusy[T statusCoder](ctx context.Context, call func() (T, error), body func(T) []byte) (T, error) {
	deadline := time.Now().Add(busyRetryTimeout)
	for {
		resp, err := call()
		if err != nil || resp.StatusCode() != 409 || busyError(body(resp)) != "INVALID_STATE" {
			return resp, err
		}
		if time.Now().Add(busyRetryInterval).After(deadline) {
			return resp, nil
		}
		select {
		case <-ctx.Done():
			return resp, nil
		case <-time.After(busyRetryInterval):
		}
	}
}

func busyError(body []byte) string {
	var problem struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(body, &problem) != nil {
		return ""
	}
	u, err := url.Parse(problem.Type)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(u.Fragment, "ERROR_")
}
