package workflows_test

import (
	"cmp"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/workflows"
	"github.com/UpCloudLtd/upcloud-go-api/v9/pkg/upcloud"
)

// TestRunTrace checks that WithTrace gets each request and its answer.
func TestRunTrace(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"operational_state":"unknown"}`))
	}))
	t.Cleanup(srv.Close)
	c, err := upcloud.NewClientWithResponses(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	var gotOp string
	var gotStatus, calls int
	run := workflows.NewRun(c, 0).WithTrace(func(_ context.Context, req workflows.Request, resp workflows.Response, _ error) {
		gotOp, gotStatus = req.OperationID, resp.Status
		calls++
	})
	if _, err := run.Env(nil, nil).Call(context.Background(), workflows.Request{OperationID: "getContainerRegistry", Method: "GET", Template: "/1.3/container-registry/{uuid}", Path: map[string]any{"uuid": "abc"}, ReplyJSON: true}); err != nil {
		t.Fatal(err)
	}
	if gotOp != "getContainerRegistry" || gotStatus != http.StatusOK {
		t.Fatalf("trace got %q %d, want getContainerRegistry 200", gotOp, gotStatus)
	}
	if calls != 1 {
		t.Fatalf("trace called %d times, want 1", calls)
	}
}

// TestRunCall checks the request that Run sends, and the answer that it returns.
func TestRunCall(t *testing.T) {
	t.Parallel()
	get := workflows.Request{OperationID: "x", Method: "GET", Template: "/1.3/x"}
	wantJSON := workflows.Request{OperationID: "x", Method: "GET", Template: "/1.3/x", ReplyJSON: true}
	tests := []struct {
		name     string
		req      workflows.Request
		status   int
		ctype    string // defaults to application/json
		reply    string
		wantReq  string
		wantCode string
		wantErr  bool
	}{
		{
			name:    "path, query and JSON body",
			req:     workflows.Request{OperationID: "x", Method: "POST", Template: "/1.3/server/{uuid}/stop", ReplyJSON: true, Path: map[string]any{"uuid": "abc"}, Query: map[string]any{"q": "a b"}, Body: map[string]any{"s": "y"}},
			status:  200,
			reply:   `{"ok":true}`,
			wantReq: `POST /1.3/server/abc/stop?q=a+b {"s":"y"}`,
		},
		{
			name:    "path value is escaped",
			req:     workflows.Request{OperationID: "x", Method: "GET", Template: "/1.3/tag/{name}", Path: map[string]any{"name": "a/b c"}},
			status:  200,
			reply:   `{}`,
			wantReq: `GET /1.3/tag/a%2Fb%20c`,
		},
		{
			name:     "error body gets its error code",
			req:      get,
			status:   409,
			reply:    `{"error":{"code":"SERVER_STATE_ILLEGAL"}}`,
			wantReq:  `GET /1.3/x`,
			wantCode: "SERVER_STATE_ILLEGAL",
		},
		{
			name:    "empty 200 where JSON is declared is an error",
			req:     wantJSON,
			status:  200,
			reply:   ``,
			wantReq: `GET /1.3/x`,
			wantErr: true,
		},
		{
			name:    "2xx body without a JSON Content-Type is an error",
			req:     wantJSON,
			status:  200,
			ctype:   "text/plain",
			reply:   `{"ok":true}`,
			wantReq: `GET /1.3/x`,
			wantErr: true,
		},
		{
			name:    "empty 204 where no JSON is declared passes",
			req:     workflows.Request{OperationID: "x", Method: "DELETE", Template: "/1.3/x"},
			status:  204,
			reply:   ``,
			wantReq: `DELETE /1.3/x`,
		},
		{
			name:    "unset path parameter is an error",
			req:     workflows.Request{OperationID: "x", Method: "GET", Template: "/1.3/x/{uuid}", Path: map[string]any{"uuid": nil}},
			status:  200,
			reply:   `{}`,
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var got string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				got = r.Method + " " + r.URL.RequestURI()
				if len(b) > 0 {
					got += " " + string(b)
				}
				w.Header().Set("Content-Type", cmp.Or(tt.ctype, "application/json"))
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.reply))
			}))
			t.Cleanup(srv.Close)
			c, err := upcloud.NewClientWithResponses(srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			resp, err := workflows.NewRun(c, 0).Env(nil, nil).Call(context.Background(), tt.req)
			if (err != nil) != tt.wantErr {
				t.Fatalf("error %v, want error %v", err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}
			if got != tt.wantReq {
				t.Fatalf("request %q, want %q", got, tt.wantReq)
			}
			if tt.wantCode != "" {
				m, _ := resp.Body.(map[string]any)
				e, _ := m["error"].(map[string]any)
				if e["code"] != tt.wantCode {
					t.Fatalf("error code %v, want %s", e["code"], tt.wantCode)
				}
			}
		})
	}
}
