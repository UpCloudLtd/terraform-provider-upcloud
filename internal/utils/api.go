package utils

import (
	"fmt"
	"net/http"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework/diag"
)

// APIResponse is implemented by all generated v9 SDK responses.
type APIResponse interface {
	StatusCode() int
	GetBody() []byte
}

// APIErrorDetail describes a response that has an unexpected status code or content.
func APIErrorDetail(status int, body []byte) string {
	detail := fmt.Sprintf("Unexpected API status code %d (%s)", status, http.StatusText(status))
	if len(body) > 0 {
		detail += ": " + string(body)
	}
	return detail
}

// CheckResponse adds an error to diags and returns false if the status code of resp is not one of the expected ones.
func CheckResponse(diags *diag.Diagnostics, summary string, resp APIResponse, expected ...int) bool {
	if slices.Contains(expected, resp.StatusCode()) {
		return true
	}
	diags.AddError(summary, APIErrorDetail(resp.StatusCode(), resp.GetBody()))
	return false
}

// CheckSuccess is like CheckResponse, but expects any 2xx status code or one of the ones listed in also.
func CheckSuccess(diags *diag.Diagnostics, summary string, resp APIResponse, also ...int) bool {
	if status := resp.StatusCode(); status >= http.StatusOK && status < http.StatusMultipleChoices {
		return true
	}
	return CheckResponse(diags, summary, resp, also...)
}
