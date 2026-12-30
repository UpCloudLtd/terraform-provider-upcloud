package utils

import (
	"net/http"
	"testing"

	v9 "github.com/UpCloudLtd/upcloud-go-api/v9/pkg/upcloud"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/stretchr/testify/assert"
)

func TestAPIErrorDetail(t *testing.T) {
	assert.Equal(t, `Unexpected API status code 409 (Conflict): {"title":"busy"}`, APIErrorDetail(http.StatusConflict, []byte(`{"title":"busy"}`)))
	assert.Equal(t, "Unexpected API status code 502 (Bad Gateway)", APIErrorDetail(http.StatusBadGateway, nil))
}

func TestCheckResponse(t *testing.T) {
	resp := &v9.DeleteObjectStorageResp{
		HTTPResponse: &http.Response{StatusCode: http.StatusNotFound},
		Body:         []byte("gone"),
	}

	var diags diag.Diagnostics
	assert.True(t, CheckResponse(&diags, "Unable to delete", resp, http.StatusNoContent, http.StatusNotFound))
	assert.Empty(t, diags)

	assert.False(t, CheckResponse(&diags, "Unable to delete", resp, http.StatusNoContent))
	assert.Equal(t, diag.Diagnostics{diag.NewErrorDiagnostic("Unable to delete", "Unexpected API status code 404 (Not Found): gone")}, diags)
}

func TestCheckSuccess(t *testing.T) {
	for _, tt := range []struct {
		status int
		also   []int
		ok     bool
	}{
		{status: http.StatusOK, ok: true},
		{status: 299, ok: true},
		{status: http.StatusMultipleChoices},
		{status: http.StatusNotFound},
		{status: http.StatusNotFound, also: []int{http.StatusNotFound}, ok: true},
	} {
		resp := &v9.DeleteObjectStorageResp{HTTPResponse: &http.Response{StatusCode: tt.status}}

		var diags diag.Diagnostics
		assert.Equal(t, tt.ok, CheckSuccess(&diags, "Unable to delete", resp, tt.also...), tt.status)
		assert.Equal(t, !tt.ok, diags.HasError(), tt.status)
	}
}
