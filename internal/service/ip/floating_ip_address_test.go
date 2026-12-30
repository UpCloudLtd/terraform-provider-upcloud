package ip

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/UpCloudLtd/upcloud-go-api/v8/upcloud/client"
	"github.com/UpCloudLtd/upcloud-go-api/v8/upcloud/service"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
)

func TestFloatingIPAddressSetZone(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"zones":{"zone":[
			{"id":"fi-hel1","public":"yes"},
			{"id":"fi-hel2","public":"yes"},
			{"id":"fi-private","public":"no","parent_zone":"fi-hel2"}
		]}}`))
	}))
	defer server.Close()

	r := &floatingIPResource{client: service.New(client.New("user", "pass", client.WithBaseURL(server.URL)))}

	for _, test := range []struct {
		name     string
		current  types.String
		returned string
		expected string
	}{
		{"keeps private zone within returned zone", types.StringValue("fi-private"), "fi-hel2", "fi-private"},
		{"uses returned zone when not the parent", types.StringValue("fi-private"), "fi-hel1", "fi-hel1"},
		{"uses returned zone when zone is unknown", types.StringUnknown(), "fi-hel2", "fi-hel2"},
	} {
		t.Run(test.name, func(t *testing.T) {
			data := floatingIPModel{Zone: test.current}

			assert.Empty(t, r.setZone(context.Background(), &data, test.returned))
			assert.Equal(t, test.expected, data.Zone.ValueString())
		})
	}
}
