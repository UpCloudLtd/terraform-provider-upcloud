package containerregistry

import (
	"context"
	"time"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/retry"
)

const (
	busyRetryInterval = 5 * time.Second
	busyRetryTimeout  = 10 * time.Minute
)

type statusCoder interface {
	StatusCode() int
}

func retryBusy[T statusCoder](ctx context.Context, call func(context.Context) (T, error), body func(T) []byte) (T, error) {
	return retryBusyWithTiming(ctx, busyRetryTimeout, busyRetryInterval, call, body)
}

func retryBusyWithTiming[T statusCoder](ctx context.Context, timeout, interval time.Duration, call func(context.Context) (T, error), body func(T) []byte) (T, error) {
	return retry.On(ctx, "INVALID_STATE", timeout, interval, call, func(r T) string {
		return retry.ErrorCode(r.StatusCode(), body(r))
	})
}
