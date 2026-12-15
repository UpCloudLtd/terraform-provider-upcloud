package codegen

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"slices"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/codegen/openapi"
)

func (r *resolver) lowerBinding(pkg string, operations resourceOperations, parts attrParts) (*ResourceBinding, error) {
	binding, err := r.lowerModel(pkg, parts)
	if err != nil {
		return nil, err
	}
	binding.Create, err = resolveRequest(binding.positions, operations.create, r.to.String())
	if err != nil {
		return nil, err
	}
	binding.Create.FunctionName = "BuildCreate" + binding.Name + "Request"
	if operations.create.Method == http.MethodPut {
		binding.Create.FunctionName = "BuildReplace" + binding.Name + "Request"
	}
	if r.res.Update != "" {
		request, requestErr := resolveRequest(binding.positions, operations.update, r.updTo.String())
		if requestErr != nil {
			return nil, requestErr
		}
		request.FunctionName = "BuildUpdate" + binding.Name + "Request"
		binding.Update = &request
	}
	binding.Read.CallBinding, err = resolveCall(binding.positions, operations.read, r.res.Read)
	if err != nil {
		return nil, err
	}
	binding.Read.Body, err = parseStatements(binding.positions, r.matchPre.String()+r.from.String())
	if err != nil {
		return nil, err
	}
	binding.DataSource, binding.Ephemeral = r.res.DataSource, r.res.Ephemeral
	if operations.list != nil {
		if err := r.lowerReadList(binding, operations.list); err != nil {
			return nil, err
		}
	}
	if r.res.IDFrom != "" && len(binding.Read.Params) == 1 && len(binding.Read.Params[0].Names) == 1 {
		// Read copies the id into the attribute, so an import sets it. The read has one path parameter, the id.
		idCopy := fmt.Sprintf("m.%s = %s\n", GoName(r.res.IDFrom), binding.Read.Params[0].Names[0].Name)
		stmts, stmtErr := parseStatements(binding.positions, idCopy)
		if stmtErr != nil {
			return nil, stmtErr
		}
		binding.Read.Prepare = append(binding.Read.Prepare, stmts...)
	}
	if r.res.Delete != "" {
		call, callErr := resolveCall(binding.positions, operations.deleteOp, r.res.Delete)
		if callErr != nil {
			return nil, callErr
		}
		if len(r.res.DeleteEmpty) > 0 {
			if err := r.emptyDelete(binding, operations.create, &call); err != nil {
				return nil, err
			}
		}
		binding.Delete = &call
	}
	return binding, nil
}

func (r *resolver) lowerModel(pkg string, parts attrParts) (*ResourceBinding, error) {
	binding := &ResourceBinding{
		positions: token.NewFileSet(), Package: pkg, Name: GoName(r.res.Name),
		ModelName: GoName(r.res.Name) + "Model", SchemaVersion: r.res.SchemaVersion,
		RetryBusy: r.res.RetryBusy,
	}
	var err error
	binding.Fields, err = parseFields(binding.positions, parts.fields)
	if err != nil {
		return nil, err
	}
	binding.Models, err = parseDeclarations(binding.positions, r.models.String())
	if err != nil {
		return nil, err
	}
	blocks := ""
	if r.blocks.Len() > 0 {
		blocks = ", Blocks: map[string]schema.Block{\n" + r.blocks.String() + "\t}"
	}
	version := fmt.Sprintf("Version: %d, ", r.res.SchemaVersion)
	if r.res.DataSource {
		version = "" // a data source schema has no version
	}
	if r.res.Description != "" {
		version += fmt.Sprintf("Description: %q, ", r.res.Description)
	}
	source := fmt.Sprintf("schema.Schema{%sAttributes: map[string]schema.Attribute{\n%s\t}%s}", version, parts.schema, blocks)
	binding.Schema, err = parser.ParseExprFrom(binding.positions, "", source, 0)
	if err != nil {
		return nil, fmt.Errorf("lower schema: %w", err)
	}
	return binding, nil
}

func resolveRequest(positions *token.FileSet, operation *openapi.Operation, body string) (RequestBinding, error) {
	statements, err := parseStatements(positions, body)
	return RequestBinding{Operation: operation.TypeName, Body: statements}, err
}

func resolveCall(positions *token.FileSet, operation *openapi.Operation, id string) (CallBinding, error) {
	parts, err := pathArgs(operation)
	if err != nil {
		return CallBinding{}, err
	}
	file, err := parser.ParseFile(positions, "", "package binding\nfunc call("+parts.sig+") {}", 0)
	if err != nil {
		return CallBinding{}, fmt.Errorf("lower path parameters: %w", err)
	}
	prepare, err := parseStatements(positions, parts.pre)
	if err != nil {
		return CallBinding{}, err
	}
	expression, err := parser.ParseExprFrom(positions, "", "call(ctx"+parts.args+")", 0)
	if err != nil {
		return CallBinding{}, fmt.Errorf("lower call arguments: %w", err)
	}
	// The fixed wrappers guarantee these node types after parsing succeeds.
	declaration, _ := file.Decls[0].(*ast.FuncDecl)
	call, _ := expression.(*ast.CallExpr)
	return CallBinding{Operation: operation.TypeName, ID: id, Params: declaration.Type.Params.List, Prepare: prepare, Args: call.Args[1:]}, nil
}

// Parsing is confined to lowering. The binding stores syntax nodes, never snippets.
func parseFields(positions *token.FileSet, source string) ([]*ast.Field, error) {
	expression, err := parser.ParseExprFrom(positions, "", "struct {"+source+"}", 0)
	if err != nil {
		return nil, fmt.Errorf("lower model fields: %w", err)
	}
	structure, _ := expression.(*ast.StructType) // The fixed wrapper is a struct type.
	return structure.Fields.List, nil
}

func parseDeclarations(positions *token.FileSet, source string) ([]ast.Decl, error) {
	file, err := parser.ParseFile(positions, "", "package binding\n"+source, 0)
	if err != nil {
		return nil, fmt.Errorf("lower model declarations: %w", err)
	}
	return file.Decls, nil
}

func parseStatements(positions *token.FileSet, source string) ([]ast.Stmt, error) {
	file, err := parser.ParseFile(positions, "", "package binding\nfunc binding() {\n"+source+"\n}", 0)
	if err != nil {
		return nil, fmt.Errorf("lower conversion statements: %w", err)
	}
	declaration, _ := file.Decls[0].(*ast.FuncDecl) // The fixed wrapper is a function declaration.
	return declaration.Body.List, nil
}

// lowerReadList makes the read of a child resource find its element in the list: Read takes the key
// as a parameter, and Match compares the key attribute of element i with it.
func (r *resolver) lowerReadList(binding *ResourceBinding, list *openapi.Field) error {
	key := r.res.Parent.Key
	i := slices.IndexFunc(r.res.Attributes, func(a AttributeConfig) bool { return a.Name == key })
	if i < 0 {
		return fmt.Errorf("parent key %q is not an attribute", key)
	}
	rf, ok := r.resp[r.res.Attributes[i].respPath()]
	if !ok || rf.Kind != openapi.Scalar || rf.IsPointer || rf.Nullable {
		return fmt.Errorf("parent key %q must be a required scalar of the list elements", key)
	}
	c, err := CodecFor(rf)
	if err != nil {
		return err
	}
	match, err := parser.ParseExprFrom(binding.positions, "", fromCall(c, rf, rf, presence{resp: true}, r.root+rf.GoPath)+".Equal(key)", 0)
	if err != nil {
		return fmt.Errorf("lower list match: %w", err)
	}
	items, err := parser.ParseExprFrom(binding.positions, "", "r.JSON200"+list.GoPath, 0)
	if err != nil {
		return fmt.Errorf("lower list items: %w", err)
	}
	file, err := parser.ParseFile(binding.positions, "", "package binding\nfunc call(key types.String) {}", 0)
	if err != nil {
		return fmt.Errorf("lower list key: %w", err)
	}
	declaration, _ := file.Decls[0].(*ast.FuncDecl) // The fixed wrapper is a function declaration.
	binding.Read.Params = append(binding.Read.Params, declaration.Type.Params.List...)
	binding.ReadList = &ReadList{Items: items, Match: match}
	return nil
}
