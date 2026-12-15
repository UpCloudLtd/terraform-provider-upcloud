package containerregistry

import (
	"context"
	"errors"
	"testing"
	"time"
)

type testResponse struct {
	status int
	body   []byte
}

func (r testResponse) StatusCode() int {
	return r.status
}

func TestRetryBusy(t *testing.T) {
	oldInterval := busyRetryInterval
	busyRetryInterval = 0
	t.Cleanup(func() { busyRetryInterval = oldInterval })

	tests := []struct {
		name       string
		responses  []testResponse
		wantStatus int
		wantCalls  int
	}{
		{
			name: "retries invalid state",
			responses: []testResponse{
				{status: 409, body: []byte(`{"type":"https://developers.upcloud.com/1.3/errors#ERROR_INVALID_STATE"}`)},
				{status: 200},
			},
			wantStatus: 200,
			wantCalls:  2,
		},
		{
			name:       "does not retry another conflict",
			responses:  []testResponse{{status: 409, body: []byte(`{"type":"https://developers.upcloud.com/1.3/errors#ERROR_CONFLICT"}`)}},
			wantStatus: 409,
			wantCalls:  1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			got, err := retryBusy(context.Background(), func() (testResponse, error) {
				resp := tt.responses[calls]
				calls++
				return resp, nil
			}, func(resp testResponse) []byte {
				return resp.body
			})
			if err != nil {
				t.Fatal(err)
			}
			if got.status != tt.wantStatus || calls != tt.wantCalls {
				t.Fatalf("got status %d after %d calls, want status %d after %d calls", got.status, calls, tt.wantStatus, tt.wantCalls)
			}
		})
	}
}

func TestRetryBusyReturnsCallError(t *testing.T) {
	wantErr := errors.New("request failed")
	_, err := retryBusy(context.Background(), func() (testResponse, error) {
		return testResponse{}, wantErr
	}, func(testResponse) []byte { return nil })
	if !errors.Is(err, wantErr) {
		t.Fatalf("got error %v, want %v", err, wantErr)
	}
}

func TestRetryBusyHonorsContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got, err := retryBusy(ctx, func() (testResponse, error) {
		return testResponse{status: 409, body: []byte(`{"type":"https://developers.upcloud.com/1.3/errors#ERROR_INVALID_STATE"}`)}, nil
	}, func(resp testResponse) []byte {
		return resp.body
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.status != 409 {
		t.Fatalf("got status %d, want the last 409 response", got.status)
	}
}

func TestRetryBusyTimeout(t *testing.T) {
	oldInterval := busyRetryInterval
	oldTimeout := busyRetryTimeout
	busyRetryInterval = time.Millisecond
	busyRetryTimeout = 5 * time.Millisecond
	t.Cleanup(func() {
		busyRetryInterval = oldInterval
		busyRetryTimeout = oldTimeout
	})

	calls := 0
	got, err := retryBusy(context.Background(), func() (testResponse, error) {
		calls++
		return testResponse{status: 409, body: []byte(`{"type":"https://developers.upcloud.com/1.3/errors#ERROR_INVALID_STATE"}`)}, nil
	}, func(resp testResponse) []byte {
		return resp.body
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.status != 409 || calls < 2 {
		t.Fatalf("got status %d after %d calls, want retries ending with 409", got.status, calls)
	}
}
