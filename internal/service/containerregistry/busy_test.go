package containerregistry

import (
	"context"
	"testing"
	"time"
)

type busyResponse struct {
	status int
	body   []byte
}

func (r busyResponse) StatusCode() int { return r.status }

func TestRetryBusyRetriesOnlyInvalidState(t *testing.T) {
	t.Parallel()
	calls := 0
	response, err := retryBusyWithTiming(t.Context(), time.Second, time.Millisecond, func(context.Context) (busyResponse, error) {
		calls++
		if calls == 1 {
			return busyResponse{status: 409, body: []byte(`{"type":"https://developers.upcloud.com/1.3/errors#ERROR_INVALID_STATE"}`)}, nil
		}
		return busyResponse{status: 200}, nil
	}, func(r busyResponse) []byte { return r.body })
	if err != nil || response.status != 200 || calls != 2 {
		t.Fatalf("got status %d after %d calls (err %v), want 200 after two calls", response.status, calls, err)
	}

	calls = 0
	response, err = retryBusyWithTiming(t.Context(), time.Second, time.Millisecond, func(context.Context) (busyResponse, error) {
		calls++
		return busyResponse{status: 409, body: []byte(`{"type":"https://developers.upcloud.com/1.3/errors#ERROR_FORBIDDEN"}`)}, nil
	}, func(r busyResponse) []byte { return r.body })
	if err != nil || response.status != 409 || calls != 1 {
		t.Fatalf("got status %d after %d calls (err %v), want one 409 response", response.status, calls, err)
	}
}
