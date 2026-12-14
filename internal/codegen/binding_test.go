package codegen //nolint:testpackage // Tests inspect compiler internals.

import (
	"go/token"
	"strings"
	"testing"
)

func TestLoweringErrors(t *testing.T) {
	t.Parallel()
	positions := token.NewFileSet()
	if _, err := parseFields(positions, "invalid !"); err == nil {
		t.Fatal("invalid model fields accepted")
	}
	if _, err := parseDeclarations(positions, "type !"); err == nil {
		t.Fatal("invalid declarations accepted")
	}
	if _, err := parseStatements(positions, "if !"); err == nil {
		t.Fatal("invalid statements accepted")
	}
	if _, err := Render(nil); err == nil {
		t.Fatal("nil binding accepted")
	}
	if _, err := Resolve(nil, "server", ResourceConfig{Name: "server"}); err == nil || !strings.Contains(err.Error(), "missing OpenAPI") {
		t.Fatalf("missing document error = %v", err)
	}
}
