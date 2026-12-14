package retry_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/retry"
)

func TestOnRetriesUntilCodeClears(t *testing.T) {
	t.Parallel()
	codes := []string{retry.ServerStateIllegal, retry.ServerStateIllegal, ""}
	calls := 0
	got, err := retry.On(context.Background(), retry.ServerStateIllegal, time.Minute, time.Millisecond, func(context.Context) (string, error) {
		calls++
		return codes[calls-1], nil
	}, func(s string) string { return s })
	if err != nil || got != "" || calls != 3 {
		t.Fatalf("got %q, %v after %d calls; want empty response after 3 calls", got, err, calls)
	}
}

func TestOnStopsAtTimeoutAndAtOtherErrors(t *testing.T) {
	t.Parallel()
	// A persistent busy code returns the last response when the timeout passes.
	got, err := retry.On(context.Background(), retry.StorageAttached, 20*time.Millisecond, time.Millisecond, func(context.Context) (string, error) {
		return retry.StorageAttached, nil
	}, func(s string) string { return s })
	if err != nil || got != retry.StorageAttached {
		t.Fatalf("timeout: got %q, %v; want the busy response and no error", got, err)
	}

	// A transport error ends the retry after one call.
	boom := errors.New("boom")
	calls := 0
	_, err = retry.On(context.Background(), retry.StorageAttached, time.Minute, time.Millisecond, func(context.Context) (string, error) {
		calls++
		return "", boom
	}, func(s string) string { return s })
	if !errors.Is(err, boom) || calls != 1 {
		t.Fatalf("transport error: got %v after %d calls; want boom after 1 call", err, calls)
	}
}

func TestOnStopsAtOtherCode(t *testing.T) {
	t.Parallel()
	calls := 0
	got, err := retry.On(context.Background(), retry.StorageAttached, time.Minute, time.Hour, func(context.Context) (string, error) {
		calls++
		return retry.StorageStateIllegal, nil
	}, func(s string) string { return s })
	if err != nil || got != retry.StorageStateIllegal || calls != 1 {
		t.Fatalf("got %q, %v after %d calls; want the other code after one call", got, err, calls)
	}
}

func TestOnStopsWhenContextEnds(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	calls := 0
	got, err := retry.On(ctx, retry.StorageAttached, time.Minute, time.Hour, func(context.Context) (string, error) {
		calls++
		cancel()
		return retry.StorageAttached, nil
	}, func(s string) string { return s })
	if err != nil || got != retry.StorageAttached || calls != 1 {
		t.Fatalf("got %q, %v after %d calls; want the busy response after cancellation", got, err, calls)
	}
}

func TestErrorCode(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		status int
		body   string
		want   string
	}{
		"error object":   {409, `{"error":{"code":"STORAGE_STATE_ILLEGAL","message":"x"}}`, "STORAGE_STATE_ILLEGAL"},
		"problem type":   {409, `{"type":"https://developers.upcloud.com/1.3/problems/#ERROR_STORAGE_ATTACHED","title":"x"}`, "STORAGE_ATTACHED"},
		"plain type":     {409, `{"type":"STORAGE_ATTACHED"}`, "STORAGE_ATTACHED"},
		"success status": {200, `{"error":{"code":"X"}}`, ""},
		"not json":       {409, `<html>`, ""},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := retry.ErrorCode(tc.status, []byte(tc.body)); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}
