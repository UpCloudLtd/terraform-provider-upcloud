package tfconv_test

import (
	"testing"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/tfconv"
)

func TestEmptyBody(t *testing.T) {
	t.Parallel()
	type body struct {
		Name  *string
		Perms *[]string
	}
	name := "x"
	if !tfconv.EmptyBody(body{}) {
		t.Error("a body without fields must be empty")
	}
	if tfconv.EmptyBody(body{Name: &name}) {
		t.Error("a body with a field must not be empty")
	}
	if tfconv.EmptyBody(body{Perms: &[]string{}}) {
		t.Error("an empty list that is set must not be empty: it clears the list")
	}
}
