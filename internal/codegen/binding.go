package codegen

import (
	"go/ast"
	"go/token"
)

// ResourceBinding is a validated resource lowered to Go syntax.
// It contains no OpenAPI document, unresolved paths, or source-code fragments.
// Resolve owns binding decisions. Render only assembles and formats these nodes.
type ResourceBinding struct {
	positions     *token.FileSet
	Package       string
	Name          string
	ModelName     string
	SchemaVersion int
	RetryBusy     bool
	Fields        []*ast.Field
	Models        []ast.Decl
	Schema        ast.Expr
	Create        RequestBinding
	Update        *RequestBinding
	Read          ReadBinding
	Delete        *CallBinding
	Collections   []ast.Decl // keyed glue of the collections: MemberOps, Collection and Indexed
	Indexed       bool       // a collection is a keyed.Indexed, whose glue uses slices
	Lifecycle     []ast.Decl // lifecycle default: the create and update calls and NewResource
	Workflows     bool       // the lifecycle runs wait workflows
	DataSource    bool       // a data source: no create request, and the datasource schema package
	Ephemeral     bool       // an ephemeral resource: the data source read, with the ephemeral package
	HasWriteOnly  bool       // a write-only attribute: the load and clear functions import tfsdk and path
	ReadList      *ReadList  // the read lists the children of a parent, see ReadList
}

// ReadList is the read of a child resource whose read operation lists all children of the parent.
// Read loops over Items and applies the element i where Match is true.
type ReadList struct {
	Items, Match ast.Expr
}

// RequestBinding builds an SDK request from Terraform model values.
type RequestBinding struct {
	FunctionName string
	Operation    string
	Body         []ast.Stmt
}

// CallBinding holds a resolved SDK operation and its Terraform path parameters.
type CallBinding struct {
	Operation string
	ID        string
	Params    []*ast.Field
	Prepare   []ast.Stmt
	Args      []ast.Expr
}

// ReadBinding adds response-to-state assignments to a resolved read operation.
type ReadBinding struct {
	CallBinding

	Body []ast.Stmt
}
