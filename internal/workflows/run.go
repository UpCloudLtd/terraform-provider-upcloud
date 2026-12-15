package workflows

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/retry"
	"github.com/UpCloudLtd/upcloud-go-api/v9/pkg/upcloud"
)

// placeholderRe finds the {name} placeholders of a path template.
var placeholderRe = regexp.MustCompile(`\{([^}]+)\}`)

// Run sends the requests of the generated workflows to one UpCloud API client.
type Run struct {
	client *upcloud.ClientWithResponses
	poll   time.Duration
	trace  func(context.Context, Request, Response, error)
}

// NewRun returns a Run for c. Each wait step sleeps for poll. The retryAfter of the spec is not used.
func NewRun(c *upcloud.ClientWithResponses, poll time.Duration) *Run {
	return &Run{client: c, poll: poll}
}

// WithTrace returns a copy of r that calls fn after each request. fn gets the request, the response and the error.
func (r *Run) WithTrace(fn func(context.Context, Request, Response, error)) *Run {
	c := *r
	c.trace = fn
	return &c
}

// Env returns the environment of a workflow. limits sets the retry limits, keyed by "workflowId/stepId".
// hooks sets the Go functions of the x-hook steps.
func (r *Run) Env(limits map[string]int, hooks map[string]func(context.Context) error) Env {
	return Env{
		Call: r.call,
		Sleep: func(ctx context.Context, d time.Duration) error {
			if r.poll <= 0 {
				return ctx.Err()
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(r.poll):
				return nil
			}
		},
		RetryLimits: limits,
		Hooks:       hooks,
	}
}

// call sends one request. An error body gets the error code that retry.ErrorCode reads, at error.code.
// A 2xx answer with ReplyJSON needs a JSON body, as the SDK requires. Other 2xx bodies pass through.
func (r *Run) call(ctx context.Context, req Request) (Response, error) {
	resp, err := r.do(ctx, req)
	if r.trace != nil {
		r.trace(ctx, req, resp, err)
	}
	return resp, err
}

// do sends one request and reads its answer. call adds the trace.
//
//nolint:wrapcheck // The SDK error text is the diagnostic detail, as before.
func (r *Run) do(ctx context.Context, req Request) (Response, error) {
	hr, err := r.request(ctx, req)
	if err != nil {
		return Response{}, err
	}
	resp, err := r.client.Client.Client.Do(hr)
	if err != nil {
		return Response{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return Response{}, fmt.Errorf("read %s response: %w", req.OperationID, err)
	}
	body, decodeErr := decodeBody(raw)
	if resp.StatusCode >= http.StatusMultipleChoices {
		return Response{Status: resp.StatusCode, Body: withErrorCode(body, retry.ErrorCode(resp.StatusCode, raw)), Raw: raw}, nil
	}
	// The SDK decodes a 2xx body only when its Content-Type is JSON.
	// shortcut: the body is checked for JSON syntax, not for the SDK types, so a 2xx body of the wrong shape passes. Add typed decoding when a workflow reads its fields.
	isJSON := len(raw) > 0 && decodeErr == nil && strings.Contains(resp.Header.Get("Content-Type"), "json")
	if req.ReplyJSON && resp.StatusCode != http.StatusNoContent && !isJSON {
		return Response{}, fmt.Errorf("HTTP %d: %s", resp.StatusCode, raw)
	}
	return Response{Status: resp.StatusCode, Body: body, Raw: raw}, nil
}

// request builds the HTTP request of a workflow request. Path values fill the template, and query values set the query.
// shortcut: query values are sent as text, so an array needs its explode rules. Add them when a workflow sends one.
func (r *Run) request(ctx context.Context, req Request) (*http.Request, error) {
	p := req.Template
	for _, m := range placeholderRe.FindAllStringSubmatch(req.Template, -1) {
		v, ok := req.Path[m[1]]
		if !ok || v == nil {
			return nil, fmt.Errorf("%s: path parameter %s is not set", req.OperationID, m[1])
		}
		p = strings.ReplaceAll(p, m[0], url.PathEscape(paramText(v)))
	}
	base, err := url.Parse(r.client.Server)
	if err != nil {
		return nil, fmt.Errorf("parse API URL: %w", err)
	}
	base.RawQuery, base.Fragment = "", ""
	u, err := url.Parse(strings.TrimSuffix(base.String(), "/") + p)
	if err != nil {
		return nil, fmt.Errorf("build %s URL: %w", req.OperationID, err)
	}
	if len(req.Query) > 0 {
		q := url.Values{}
		for k, v := range req.Query {
			if v != nil {
				q.Set(k, paramText(v))
			}
		}
		u.RawQuery = q.Encode()
	}
	var body io.Reader
	if req.Body != nil {
		b, err := json.Marshal(req.Body)
		if err != nil {
			return nil, fmt.Errorf("encode %s body: %w", req.OperationID, err)
		}
		body = bytes.NewReader(b)
	}
	hr, err := http.NewRequestWithContext(ctx, req.Method, u.String(), body)
	if err != nil {
		return nil, fmt.Errorf("build %s request: %w", req.OperationID, err)
	}
	if req.ContentType != "" {
		hr.Header.Set("Content-Type", req.ContentType)
	}
	for _, edit := range r.client.RequestEditors {
		if err := edit(ctx, hr); err != nil {
			return nil, err
		}
	}
	return hr, nil
}

// paramText returns the text of a path or query value. A JSON string gives its text. Other values give their JSON.
func paramText(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	var s string
	if json.Unmarshal(b, &s) == nil {
		return s
	}
	return string(b)
}

// decodeBody decodes a JSON response body. An empty body decodes to nil.
func decodeBody(raw []byte) (any, error) {
	var body any
	if len(raw) == 0 {
		return body, nil
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	return body, nil
}

// withErrorCode sets error.code of a decoded error body to the code that retry.ErrorCode reads.
// An empty code is set too, so a body with another error.code cannot pass the check.
func withErrorCode(body any, code string) any {
	m, ok := body.(map[string]any)
	if !ok {
		m = map[string]any{}
	}
	e, ok := m["error"].(map[string]any)
	if !ok {
		e = map[string]any{}
	}
	e["code"] = code
	m["error"] = e
	return m
}
