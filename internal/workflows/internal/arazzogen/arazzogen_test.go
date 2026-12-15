package arazzogen_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/UpCloudLtd/terraform-provider-upcloud/internal/workflows/internal/arazzogen"
)

// testSpec defines the operation op, which the test workflows call. pathSpec adds pathOp with a path parameter.
const testSpec = `{"paths": {"/x": {"get": {"operationId": "op"}}, "/x/{id}": {"get": {"operationId": "pathOp"}}}}`

// oneStep wraps the step lines of a test case in a workflow with one step.
const oneStep = `
workflows:
  - workflowId: w
    steps:
      - stepId: s
        operationId: op
`

// TestGenerateGoto checks that an onSuccess goto jumps to a label before the later step.
func TestGenerateGoto(t *testing.T) {
	t.Parallel()
	src := `
workflows:
  - workflowId: w
    steps:
      - stepId: s
        operationId: op
        onSuccess:
          - name: skip
            type: goto
            stepId: t
            criteria:
              - condition: $statusCode == 200
      - stepId: u
        operationId: op
      - stepId: t
        operationId: op
`
	out, err := arazzogen.Generate("x.yaml", []byte(src), []byte(testSpec))
	if err != nil {
		t.Fatal(err)
	}
	for _, re := range []string{`if resp\.Status == 200 \{\s+goto s2\s+\}`, `s2:\s+// step t`} {
		if !regexp.MustCompile(re).Match(out) {
			t.Errorf("want %s in:\n%s", re, out)
		}
	}
	if strings.Contains(string(out), "s1:") {
		t.Errorf("label s1 has no goto, want none in:\n%s", out)
	}
}

func TestGenerateRejectsUnsupported(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		src  string
	}{
		{"onSuccess goto to a missing step", oneStep + `        onSuccess:
          - name: n
            type: goto
            stepId: t
`},
		{"onSuccess goto to itself", oneStep + `        onSuccess:
          - name: n
            type: goto
            stepId: s
`},
		{"stepId on end", oneStep + `        onSuccess:
          - name: n
            type: end
            stepId: s
`},
		{"stepId on onFailure retry", oneStep + `        onFailure:
          - name: r
            type: retry
            retryAfter: 5
            retryLimit: 3
            stepId: ""
`},
		{"hook with operationId", oneStep + `        x-hook: check
`},
		{"hook with onFailure", `
workflows:
  - workflowId: w
    steps:
      - stepId: s
        x-hook: check
        onFailure:
          - name: r
            type: end
`},
		{"hook retries a workflow with a hook", `
workflows:
  - workflowId: child
    steps:
      - stepId: h
        x-hook: check
  - workflowId: parent
    steps:
      - stepId: c
        workflowId: child
        successCriteria: [{condition: $statusCode == 200}]
        onFailure:
          - name: r
            type: retry
            retryAfter: 1
            retryLimit: 2
`},
		{"hook with x-replyJSON true", `
workflows:
  - workflowId: w
    steps:
      - stepId: s
        x-hook: check
        x-replyJSON: true
`},
		{"hook with x-replyJSON false", `
workflows:
  - workflowId: w
    steps:
      - stepId: s
        x-hook: check
        x-replyJSON: false
`},
		{"goto without stepId", oneStep + `        onSuccess:
          - name: n
            type: goto
`},
		{"duplicate stepId", `
workflows:
  - workflowId: w
    steps:
      - stepId: s
        operationId: op
        onSuccess:
          - name: n
            type: goto
            stepId: t
      - stepId: t
        operationId: op
      - stepId: t
        operationId: op
`},
		{"onSuccess goto backwards", `
workflows:
  - workflowId: w
    steps:
      - stepId: s
        operationId: op
      - stepId: t
        operationId: op
        onSuccess:
          - name: n
            type: goto
            stepId: s
`},
		{"unknown requestBody key", oneStep + `        requestBody:
          payload: {a: 1}
          replacements: []
`},
		{"retry without retryLimit", oneStep + `        onFailure:
          - name: r
            type: retry
            retryAfter: 5
`},
		{"negative retryLimit", oneStep + `        onFailure:
          - name: r
            type: retry
            retryAfter: 5
            retryLimit: -1
`},
		{"NaN retryAfter", oneStep + `        onFailure:
          - name: r
            type: retry
            retryAfter: .nan
            retryLimit: 1
`},
		{"infinite retryAfter", oneStep + `        onFailure:
          - name: r
            type: retry
            retryAfter: .inf
            retryLimit: 1
`},
		{"negative infinite retryAfter", oneStep + `        onFailure:
          - name: r
            type: retry
            retryAfter: -.inf
            retryLimit: 1
`},
		{"retryAfter overflows Duration", oneStep + `        onFailure:
          - name: r
            type: retry
            retryAfter: 1e10
            retryLimit: 1
`},
		{"status code overflows int", oneStep + `        successCriteria:
          - condition: $statusCode == 999999999999999999999
`},
		{"status code below 100", oneStep + `        successCriteria:
          - condition: $statusCode == 0
`},
		{"JSON Pointer index overflows int", oneStep + `        successCriteria:
          - condition: $response.body#/items/9223372036854775808 == 'x'
`},
		{"header parameter", oneStep + `        parameters:
          - {name: q, in: header, value: $inputs.q}
`},
		{"JSON Pointer escape", oneStep + `        successCriteria:
          - condition: $response.body#/a~1b == 'x'
`},
		{"JSON Pointer array index", oneStep + `        successCriteria:
          - condition: $response.body#/items/0 == 'x'
`},
		{"runtime expression in payload", oneStep + `        requestBody:
          payload: {a: $steps.s.outputs.id}
`},
		{"unknown step key", oneStep + `        outputs: {}
`},
		{"unknown sourceDescription key", `
sourceDescriptions:
  - name: upcloud
    url: spec.json
    type: openapi
    bogus: true
workflows: []
`},
		{"missing operationId", `
workflows:
  - workflowId: w
    steps:
      - stepId: s
`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if _, err := arazzogen.Generate("x.yaml", []byte(tt.src), []byte(testSpec)); err == nil {
				t.Fatalf("Generate accepted %s, want error", tt.name)
			}
		})
	}
}

// TestGenerateFractionalRetry checks that a fractional retryAfter keeps its value.
func TestGenerateFractionalRetry(t *testing.T) {
	t.Parallel()
	src := oneStep + `        successCriteria:
          - condition: $statusCode == 200
        onFailure:
          - name: r
            type: retry
            retryAfter: 0.5
            retryLimit: 1
            criteria:
              - condition: $statusCode == 500
`
	out, err := arazzogen.Generate("x.yaml", []byte(src), []byte(testSpec))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "seconds(0.5)") {
		t.Fatalf("output lacks seconds(0.5):\n%s", out)
	}
}

// TestGenerateOptionalInput checks that only required inputs are checked, and an optional input may be absent.
func TestGenerateOptionalInput(t *testing.T) {
	t.Parallel()
	src := `
workflows:
  - workflowId: w
    inputs:
      required: [uuid]
      properties:
        uuid: {type: string, format: uuid}
        host: {type: integer}
    steps:
      - stepId: s
        operationId: pathOp
        parameters:
          - {name: id, in: path, value: $inputs.uuid}
        requestBody:
          payload:
            server:
              host: $inputs.host
`
	out, err := arazzogen.Generate("x.yaml", []byte(src), []byte(testSpec))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), `missingInput("host")`) || !strings.Contains(string(out), `missingInput("uuid")`) {
		t.Fatalf("want a check for uuid only:\n%s", out)
	}
}

// TestGenerateInputStructs checks the input struct of a workflow. An optional input is a pointer, and Map leaves it out when nil.
func TestGenerateInputStructs(t *testing.T) {
	t.Parallel()
	src := `
workflows:
  - workflowId: w
    inputs:
      required: [uuid, body]
      properties:
        uuid: {type: string, format: uuid}
        body: {type: object, x-goType: upcloud.Thing}
        host: {type: integer}
        server_uuid: {type: string, format: uuid}
    steps:
      - stepId: s
        operationId: op
`
	out, err := arazzogen.Generate("x.yaml", []byte(src), []byte(testSpec))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"upcloud.Thing", "*int64", "uuid.UUID", "*uuid.UUID",
		`"uuid": in.Uuid`, "if in.Host != nil {", "github.com/google/uuid", "github.com/UpCloudLtd/upcloud-go-api/v9/pkg/upcloud",
	} {
		if !strings.Contains(string(out), want) {
			t.Errorf("want %q in output:\n%s", want, out)
		}
	}
}

// TestGenerateRejectsNameCollision checks that an input struct cannot share a name with a workflow function.
func TestGenerateRejectsNameCollision(t *testing.T) {
	t.Parallel()
	src := `
workflows:
  - workflowId: foo
    inputs:
      properties:
        n: {type: string}
    steps:
      - stepId: s
        operationId: op
  - workflowId: fooInputs
    steps:
      - stepId: s
        operationId: op
`
	if _, err := arazzogen.Generate("x.yaml", []byte(src), []byte(testSpec)); err == nil {
		t.Fatal("want an error for a struct name that is a workflow name")
	}
}

// TestGenerateRejectsUndeclaredMessageInput checks that a step message cannot name an input with no property.
func TestGenerateRejectsUndeclaredMessageInput(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"x-errorSummary", "x-errorHint", "x-waitError", "x-notFound", "x-notFoundSummary"} {
		src := oneStep + "        " + key + ": bad {nosuch}\n"
		if _, err := arazzogen.Generate("x.yaml", []byte(src), []byte(testSpec)); err == nil || !strings.Contains(err.Error(), "nosuch") {
			t.Errorf("%s: want an error that names nosuch, got %v", key, err)
		}
	}
}

// kindSpec defines intOp with an integer path parameter and uuidOp with a uuid path parameter.
const kindSpec = `{"paths": {"/n/{n}": {"get": {"operationId": "intOp", "parameters": [{"$ref": "#/components/parameters/n"}]}}, "/u/{u}": {"get": {"operationId": "uuidOp", "parameters": [{"$ref": "#/components/parameters/u"}]}}}, "components": {"parameters": {"n": {"name": "n", "in": "path", "schema": {"type": "integer"}}, "u": {"name": "u", "in": "path", "schema": {"$ref": "#/components/schemas/id"}}}, "schemas": {"id": {"type": "string", "format": "uuid"}}}}`

// TestGenerateParamKinds checks that an input bound to an integer or uuid parameter has the matching Go type.
func TestGenerateParamKinds(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		inputs, op string
		wantErr    bool
	}{
		"integer ok":        {"n: {type: integer}", "intOp", false},
		"integer as string": {"n: {type: string}", "intOp", true},
		"uuid ok":           {"u: {type: string, format: uuid}", "uuidOp", false},
		"uuid as string":    {"u: {type: string}", "uuidOp", true},
	}
	for name, tc := range cases {
		param := "n"
		if tc.op == "uuidOp" {
			param = "u"
		}
		src := "\nworkflows:\n  - workflowId: w\n    inputs:\n      properties:\n        " + tc.inputs + "\n    steps:\n      - stepId: s\n        operationId: " + tc.op +
			"\n        parameters:\n          - {name: " + param + ", in: path, value: $inputs." + param + "}\n"
		_, err := arazzogen.Generate("x.yaml", []byte(src), []byte(kindSpec))
		if (err != nil) != tc.wantErr {
			t.Errorf("%s: err = %v, want error %v", name, err, tc.wantErr)
		}
	}
}

// TestGenerateParamKindErrors checks the mismatch and the $ref errors of the parameter kinds.
func TestGenerateParamKindErrors(t *testing.T) {
	t.Parallel()
	cases := map[string]struct{ spec, op, param, in, want string }{
		"path item integer":     {`{"paths": {"/p/{p}": {"parameters": [{"name": "p", "in": "path", "schema": {"type": "integer"}}], "get": {"operationId": "op"}}}}`, "op", "p", "path", "is an integer"},
		"query integer":         {`{"paths": {"/q": {"get": {"operationId": "op", "parameters": [{"name": "q", "in": "query", "schema": {"type": "integer"}}]}}}}`, "op", "q", "query", "is an integer"},
		"chained parameter ref": {`{"paths": {"/c/{c}": {"get": {"operationId": "op", "parameters": [{"$ref": "#/components/parameters/alias"}]}}}, "components": {"parameters": {"alias": {"$ref": "#/components/parameters/n"}, "n": {"name": "c", "in": "path", "schema": {"type": "integer"}}}}}`, "op", "c", "path", "a $ref to a $ref"},
		"missing parameter ref": {`{"paths": {"/m/{m}": {"get": {"operationId": "op", "parameters": [{"$ref": "#/components/parameters/nope"}]}}}}`, "op", "m", "path", "not in components.parameters"},
		"schema ref cycle":      {`{"paths": {"/y/{y}": {"get": {"operationId": "op", "parameters": [{"name": "y", "in": "path", "schema": {"$ref": "#/components/schemas/loop"}}]}}}, "components": {"schemas": {"loop": {"$ref": "#/components/schemas/loop"}}}}`, "op", "y", "path", "too deep"},
		"uuid as string":        {kindSpec, "uuidOp", "u", "path", "is a uuid"},
	}
	for name, tc := range cases {
		src := "\nworkflows:\n  - workflowId: w\n    inputs:\n      properties:\n        " + tc.param + ": {type: string}\n    steps:\n      - stepId: s\n        operationId: " + tc.op +
			"\n        parameters:\n          - {name: " + tc.param + ", in: " + tc.in + ", value: $inputs." + tc.param + "}\n"
		_, err := arazzogen.Generate("x.yaml", []byte(src), []byte(tc.spec))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want a message with %q", name, err, tc.want)
		}
	}
}

// TestGenerateParamKindOverride checks that an operation parameter overrides the path item parameter of the same name,
// and that a type list in a schema is not an error.
func TestGenerateParamKindOverride(t *testing.T) {
	t.Parallel()
	spec := `{"paths": {"/p/{p}": {"parameters": [{"name": "p", "in": "path", "schema": {"type": "integer"}}], "get": {"operationId": "op", "parameters": [{"name": "p", "in": "path", "schema": {"type": "string"}}]}}, "/t": {"get": {"operationId": "other", "parameters": [{"name": "t", "in": "query", "schema": {"type": ["string", "null"]}}]}}}}`
	src := "\nworkflows:\n  - workflowId: w\n    inputs:\n      properties:\n        p: {type: string}\n    steps:\n      - stepId: s\n        operationId: op\n        parameters:\n          - {name: p, in: path, value: $inputs.p}\n"
	if _, err := arazzogen.Generate("x.yaml", []byte(src), []byte(spec)); err != nil {
		t.Fatalf("want the string override accepted: %v", err)
	}
}

// bodySpec defines addThing with a request body that is a $ref to components.requestBodies.
const bodySpec = `{"paths": {"/b": {"post": {"operationId": "addThing", "requestBody": {"$ref": "#/components/requestBodies/thing"}}}, "/n": {"get": {"operationId": "noBody"}}}, "components": {"requestBodies": {"thing": {"content": {"application/json": {"schema": {"$ref": "#/components/schemas/widget"}}}}}, "schemas": {"widget": {"type": "object"}}}}`

// TestGenerateBodyTypes checks that a body input has an SDK type that the operation takes.
func TestGenerateBodyTypes(t *testing.T) {
	t.Parallel()
	cases := map[string]struct{ op, goType, want string }{
		"alias":       {"addThing", "upcloud.AddThingJSONRequestBody", ""},
		"schema name": {"addThing", "upcloud.Widget", ""},
		"other type":  {"addThing", "upcloud.Other", "takes AddThingJSONRequestBody or Widget"},
		"no body":     {"noBody", "upcloud.Widget", "takes no JSON body"},
	}
	for name, tc := range cases {
		src := "\nworkflows:\n  - workflowId: w\n    inputs:\n      properties:\n        body: {type: object, x-goType: " + tc.goType + "}\n    steps:\n      - stepId: s\n        operationId: " + tc.op +
			"\n        requestBody:\n          payload: $inputs.body\n"
		_, err := arazzogen.Generate("x.yaml", []byte(src), []byte(bodySpec))
		if tc.want == "" && err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("%s: err = %v, want %q", name, err, tc.want)
		}
	}
}

// TestGenerateBodyRefErrors checks the bodies that the generator rejects: XML only, and $ref errors.
func TestGenerateBodyRefErrors(t *testing.T) {
	t.Parallel()
	cases := map[string]struct{ spec, op, want string }{
		"xml only":                {`{"paths": {"/x": {"post": {"operationId": "xmlOp", "requestBody": {"content": {"application/xml": {"schema": {"$ref": "#/components/schemas/widget"}}}}}}}, "components": {"schemas": {"widget": {"type": "object"}}}}`, "xmlOp", "takes no JSON body"},
		"missing requestBody ref": {`{"paths": {"/m": {"post": {"operationId": "op", "requestBody": {"$ref": "#/components/requestBodies/nope"}}}}}`, "op", "is not in components.requestBodies"},
		"chained requestBody ref": {`{"paths": {"/c": {"post": {"operationId": "op", "requestBody": {"$ref": "#/components/requestBodies/a"}}}}, "components": {"requestBodies": {"a": {"$ref": "#/components/requestBodies/b"}, "b": {"content": {"application/json": {"schema": {"type": "object"}}}}}}}`, "op", "a $ref to a $ref"},
	}
	for name, tc := range cases {
		src := "\nworkflows:\n  - workflowId: w\n    inputs:\n      properties:\n        body: {type: object, x-goType: upcloud.Widget}\n    steps:\n      - stepId: s\n        operationId: " + tc.op +
			"\n        requestBody:\n          payload: $inputs.body\n"
		_, err := arazzogen.Generate("x.yaml", []byte(src), []byte(tc.spec))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", name, err, tc.want)
		}
	}
}

// TestGenerateSkipsXMLStep checks that a step with an XML content type is not checked against the JSON body types.
func TestGenerateSkipsXMLStep(t *testing.T) {
	t.Parallel()
	spec := `{"paths": {"/x": {"post": {"operationId": "xmlOp", "requestBody": {"content": {"application/xml": {"schema": {"$ref": "#/components/schemas/widget"}}}}}}}, "components": {"schemas": {"widget": {"type": "object"}}}}`
	src := "\nworkflows:\n  - workflowId: w\n    inputs:\n      properties:\n        body: {type: object, x-goType: upcloud.Widget}\n    steps:\n      - stepId: s\n        operationId: xmlOp\n        requestBody:\n          contentType: application/xml\n          payload: $inputs.body\n"
	if _, err := arazzogen.Generate("x.yaml", []byte(src), []byte(spec)); err != nil {
		t.Fatalf("want an XML step accepted: %v", err)
	}
}

// TestGenerateJSONMediaTypes checks that a JSON media type with parameters counts as JSON, and a longer type does not.
func TestGenerateJSONMediaTypes(t *testing.T) {
	t.Parallel()
	spec := `{"paths": {"/a": {"post": {"operationId": "mt1", "requestBody": {"content": {"Application/JSON; charset=utf-8": {"schema": {"type": "object"}}}}}}, "/b": {"post": {"operationId": "mt2", "requestBody": {"content": {"application/json-extra": {"schema": {"type": "object"}}}}}}}}`
	cases := map[string]struct {
		op, goType string
		wantErr    bool
	}{
		"json with charset": {"mt1", "upcloud.Mt1JSONRequestBody", false},
		"longer media type": {"mt2", "upcloud.Mt2JSONRequestBody", true},
	}
	for name, tc := range cases {
		src := "\nworkflows:\n  - workflowId: w\n    inputs:\n      properties:\n        body: {type: object, x-goType: " + tc.goType + "}\n    steps:\n      - stepId: s\n        operationId: " + tc.op +
			"\n        requestBody:\n          payload: $inputs.body\n"
		_, err := arazzogen.Generate("x.yaml", []byte(src), []byte(spec))
		if (err != nil) != tc.wantErr {
			t.Errorf("%s: err = %v, want error %v", name, err, tc.wantErr)
		}
	}
}

// getThingSpec defines getThing, which replies 200 with JSON.
const getThingSpec = `{"paths": {"/t": {"get": {"operationId": "getThing", "responses": {"200": {"description": "ok", "content": {"application/json": {"schema": {"type": "object"}}}}}}}}}`

// TestGenerateReplyType checks the decode function of a workflow with an x-replyType, and a name that the reply does not have.
func TestGenerateReplyType(t *testing.T) {
	t.Parallel()
	src := "\nworkflows:\n  - workflowId: w\n    x-replyType: upcloud.GetThing200\n    steps:\n      - stepId: s\n        operationId: getThing\n"
	out, err := arazzogen.Generate("x.yaml", []byte(src), []byte(getThingSpec))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"func DecodeW(out Outcome) (upcloud.GetThing200, error)", "json.Unmarshal(out.Raw, &v)", "if out.Status != 200 {", "\"encoding/json\""} {
		if !strings.Contains(string(out), want) {
			t.Errorf("want %q in output:\n%s", want, out)
		}
	}
	bad := strings.Replace(src, "upcloud.GetThing200", "upcloud.Other200", 1)
	if _, err := arazzogen.Generate("x.yaml", []byte(bad), []byte(getThingSpec)); err == nil || !strings.Contains(err.Error(), "replies") {
		t.Fatalf("want a reply name error, got %v", err)
	}
}

// TestGenerateReplyTypeRejects checks the x-replyType cases that could decode the wrong body.
func TestGenerateReplyTypeRejects(t *testing.T) {
	t.Parallel()
	cases := map[string]struct{ src, want string }{
		"early end":         {"\nworkflows:\n  - workflowId: w\n    x-replyType: upcloud.GetThing200\n    steps:\n      - stepId: a\n        operationId: getThing\n        onSuccess:\n          - {name: stop, type: end}\n      - stepId: b\n        operationId: getThing\n", "onSuccess"},
		"decode name clash": {"\nworkflows:\n  - workflowId: w\n    x-replyType: upcloud.GetThing200\n    steps:\n      - stepId: s\n        operationId: getThing\n  - workflowId: decodeW\n    steps:\n      - stepId: s\n        operationId: getThing\n", "repeats"},
	}
	for name, tc := range cases {
		_, err := arazzogen.Generate("x.yaml", []byte(tc.src), []byte(getThingSpec))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", name, err, tc.want)
		}
	}
}

// TestGenerateRejectsUndeclaredInput checks that a step cannot read an input that has no property.
func TestGenerateRejectsUndeclaredInput(t *testing.T) {
	t.Parallel()
	src := oneStep + `        parameters:
          - {name: search, in: query, value: $inputs.search}
`
	if _, err := arazzogen.Generate("x.yaml", []byte(src), []byte(testSpec)); err == nil {
		t.Fatal("want an error for an input with no property")
	}
}

// TestGenerateRejectsRepeatedWorkflow checks that two workflows cannot share a workflowId.
func TestGenerateRejectsRepeatedWorkflow(t *testing.T) {
	t.Parallel()
	src := oneStep + strings.TrimPrefix(oneStep, "\nworkflows:\n")
	_, err := arazzogen.Generate("x.yaml", []byte(src), []byte(testSpec))
	if err == nil || !strings.Contains(err.Error(), "repeats") {
		t.Fatalf("want a repeats error, got %v", err)
	}
}

// TestGenerateRejectsBadInputs checks the input schemas that the generator does not support.
func TestGenerateRejectsBadInputs(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"object without x-goType":   "      required: [body]\n      properties:\n        body: {type: object}\n",
		"required without property": "      required: [uuid]\n",
		"unknown type":              "      properties:\n        n: {type: boolean}\n",
		"bad x-goType":              "      properties:\n        body: {type: object, x-goType: \"a b\"}\n",
		"unimported x-goType":       "      properties:\n        body: {type: object, x-goType: http.Request}\n",
		"input name":                "      properties:\n        Bad: {type: string}\n",
		"input extra key":           "      properties:\n        n: {type: string, x-foo: 1}\n",
		"field collision":           "      properties:\n        a_b: {type: string}\n        a__b: {type: string}\n",
		"reserved Map field":        "      properties:\n        map: {type: string}\n",
		"extra workflow inputs key": "      extra: 1\n      properties:\n        n: {type: string}\n",
		"inputs type array":         "      type: array\n      properties:\n        n: {type: string}\n",
	}
	for name, inputs := range cases {
		src := "\nworkflows:\n  - workflowId: w\n    inputs:\n" + inputs + "    steps:\n      - stepId: s\n        operationId: op\n"
		if _, err := arazzogen.Generate("x.yaml", []byte(src), []byte(testSpec)); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

// TestGenerateExplicitNull checks that an explicit null stays in the body.
func TestGenerateExplicitNull(t *testing.T) {
	t.Parallel()
	src := oneStep + `        requestBody:
          payload: {a: null}
`
	out, err := arazzogen.Generate("x.yaml", []byte(src), []byte(testSpec))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `"a": jsonNull{}`) {
		t.Fatalf("output lacks the explicit null:\n%s", out)
	}
}

// TestGenerateRejectsRetryAndWorkflowSteps checks the rules for x-retryTimeout and workflow steps.
func TestGenerateRejectsRetryAndWorkflowSteps(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		src  string
	}{
		{"limit and timeout", oneStep + `        onFailure:
          - name: r
            type: retry
            retryAfter: 5
            retryLimit: 2
            x-retryTimeout: 60
`},
		{"timeout without retryAfter", oneStep + `        onFailure:
          - name: r
            type: retry
            x-retryTimeout: 60
`},
		{"unknown workflowId", `
workflows:
  - workflowId: w
    steps:
      - stepId: s
        workflowId: missing
`},
		{"workflow step with requestBody", `
workflows:
  - workflowId: w
    steps:
      - stepId: s
        workflowId: w
        requestBody:
          payload: {a: 1}
`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if _, err := arazzogen.Generate("x.yaml", []byte(tt.src), []byte(testSpec)); err == nil {
				t.Fatalf("Generate accepted %s, want error", tt.name)
			}
		})
	}
}

// TestGenerateTimeoutBudget checks that x-retryTimeout emits a budget and an override key.
func TestGenerateTimeoutBudget(t *testing.T) {
	t.Parallel()
	src := oneStep + `        onFailure:
          - name: r
            type: retry
            retryAfter: 5
            x-retryTimeout: 60
            criteria:
              - condition: $statusCode == 409
`
	out, err := arazzogen.Generate("x.yaml", []byte(src), []byte(testSpec))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `env.Timeouts["w/s"]`) || !strings.Contains(string(out), "budget.Err()") {
		t.Fatalf("output lacks the budget:\n%s", out)
	}
}

// TestGenerateRejectsWorkflowParameterExtra checks that a workflow step parameter with an unknown key is rejected.
func TestGenerateRejectsWorkflowParameterExtra(t *testing.T) {
	t.Parallel()
	src := `
workflows:
  - workflowId: w
    steps:
      - stepId: s
        workflowId: w
        parameters:
          - {name: uuid, value: $inputs.uuid, bogus: 1}
`
	if _, err := arazzogen.Generate("x.yaml", []byte(src), []byte(testSpec)); err == nil {
		t.Fatal("Generate accepted an unknown parameter key, want error")
	}
}

// TestGenerateFractionalBudget checks that a fractional x-retryTimeout is a valid Go duration.
func TestGenerateFractionalBudget(t *testing.T) {
	t.Parallel()
	src := oneStep + `        onFailure:
          - name: r
            type: retry
            retryAfter: 5
            x-retryTimeout: 0.5
            criteria:
              - condition: $statusCode == 409
`
	out, err := arazzogen.Generate("x.yaml", []byte(src), []byte(testSpec))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "timeout := seconds(0.5)") {
		t.Fatalf("output lacks seconds(0.5):\n%s", out)
	}
}

// TestGenerateRejectsCycles checks that workflows that call each other in a loop are rejected.
func TestGenerateRejectsCycles(t *testing.T) {
	t.Parallel()
	src := `
workflows:
  - workflowId: a
    steps:
      - stepId: s
        workflowId: b
  - workflowId: b
    steps:
      - stepId: s
        workflowId: a
`
	if _, err := arazzogen.Generate("x.yaml", []byte(src), []byte(testSpec)); err == nil {
		t.Fatal("Generate accepted a workflow cycle, want error")
	}
}

// TestGenerateQueryParameter checks that a query parameter goes to Request.Query.
func TestGenerateQueryParameter(t *testing.T) {
	t.Parallel()
	src := strings.Replace(oneStep, "    steps:", "    inputs:\n      properties:\n        search: {type: string}\n    steps:", 1) + `        parameters:
          - {name: search, in: query, value: $inputs.search}
`
	out, err := arazzogen.Generate("x.yaml", []byte(src), []byte(testSpec))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `Query: map[string]any{"search": inputs["search"]}`) {
		t.Fatalf("output lacks the query:\n%s", out)
	}
}

// TestGenerateRejectsUnknownOperation checks that a step needs an operationId that the spec has.
func TestGenerateRejectsUnknownOperation(t *testing.T) {
	t.Parallel()
	src := strings.Replace(oneStep, "operationId: op", "operationId: nope", 1)
	if _, err := arazzogen.Generate("x.yaml", []byte(src), []byte(testSpec)); err == nil {
		t.Fatal("Generate accepted an operationId that the spec lacks, want error")
	}
}

// TestGenerateRejectsPathMismatch checks that path parameters match the placeholders of the path template.
func TestGenerateRejectsPathMismatch(t *testing.T) {
	t.Parallel()
	missing := strings.Replace(oneStep, "operationId: op", "operationId: pathOp", 1)
	extra := oneStep + `        parameters:
          - {name: other, in: path, value: $inputs.other}
`
	if _, err := arazzogen.Generate("x.yaml", []byte(missing), []byte(testSpec)); err == nil {
		t.Fatal("Generate accepted a path placeholder with no parameter, want error")
	}
	if _, err := arazzogen.Generate("x.yaml", []byte(extra), []byte(testSpec)); err == nil {
		t.Fatal("Generate accepted a path parameter missing from the template, want error")
	}
}

// replySpec has a GET with a JSON 200 behind a $ref, and a DELETE with only a 204.
const replySpec = `{"paths": {"/x": {"get": {"operationId": "op", "responses": {"200": {"$ref": "#/components/responses/ok"}}}},
	"/y": {"delete": {"operationId": "del", "responses": {"204": {"description": "none"}}}}},
	"components": {"responses": {"ok": {"content": {"application/json": {}}}}}}`

// TestGenerateStepMessages checks that the x- messages of a step go to its failure outcomes.
func TestGenerateStepMessages(t *testing.T) {
	t.Parallel()
	src := strings.Replace(strings.Replace(oneStep, "    steps:", "    inputs:\n      properties:\n        name: {type: string}\n    steps:", 1), "        operationId: op\n", "        operationId: op\n        x-errorSummary: Unable to test {name}\n        x-errorHint: Try again\n        x-waitError: Waiting\n        x-notFound: missing {name}\n        x-notFoundSummary: Missing\n", 1)
	out, err := arazzogen.Generate("x.yaml", []byte(src), []byte(testSpec))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `Success: true, Summary: expand("Unable to test {name}", inputs)`) {
		t.Fatalf("want the summary on the success outcome in:\n%s", out)
	}
	for _, want := range []string{`Summary: expand("Unable to test {name}", inputs)`, `Hint: "Try again"`, `Waiting: "Waiting"`, `NotFound: expand("missing {name}", inputs)`, `NotFoundSummary: "Missing"`} {
		if !strings.Contains(string(out), want) {
			t.Fatalf("want %s in:\n%s", want, out)
		}
	}
}

// TestGenerateReplyJSON checks that ReplyJSON follows a JSON 2xx response, through a $ref, or x-replyJSON.
func TestGenerateReplyJSON(t *testing.T) {
	t.Parallel()
	del := strings.Replace(oneStep, "operationId: op", "operationId: del", 1)
	forced := strings.Replace(del, "        operationId: del\n", "        operationId: del\n        x-replyJSON: true\n", 1)
	for src, want := range map[string]string{oneStep: "ReplyJSON: true", del: "ReplyJSON: false", forced: "ReplyJSON: true"} {
		out, err := arazzogen.Generate("x.yaml", []byte(src), []byte(replySpec))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(out), want) {
			t.Fatalf("want %q in:\n%s", want, out)
		}
	}
}

// TestGenerateStringParamObjectInput checks that an SDK object input cannot bind to a plain string parameter.
// A oneOf string schema, such as the ip parameter of the server workflows, still takes an object input.
func TestGenerateStringParamObjectInput(t *testing.T) {
	t.Parallel()
	spec := `{"paths": {"/s/{s}": {"delete": {"operationId": "plainOp", "parameters": [{"name": "s", "in": "path", "schema": {"type": "string"}}]}}, "/q": {"delete": {"operationId": "queryOp", "parameters": [{"name": "q", "in": "query", "schema": {"type": "string"}}]}}, "/o/{o}": {"delete": {"operationId": "oneOfOp", "parameters": [{"name": "o", "in": "path", "schema": {"$ref": "#/components/schemas/either"}}]}}}, "components": {"schemas": {"either": {"oneOf": [{"type": "string"}, {"type": "integer"}]}}}}`
	cases := map[string]struct {
		op, param, in, input string
		wantErr              bool
	}{
		"plain string, object input":       {"plainOp", "s", "path", "{type: object, x-goType: upcloud.ServerIpAddress}", true},
		"plain string, string input":       {"plainOp", "s", "path", "{type: string}", false},
		"plain string, named string input": {"plainOp", "s", "path", "{type: string, x-goType: upcloud.ServerState}", false},
		"query string, object input":       {"queryOp", "q", "query", "{type: object, x-goType: upcloud.ServerState}", false},
		"oneOf, object input":              {"oneOfOp", "o", "path", "{type: object, x-goType: upcloud.ServerIpAddress}", false},
	}
	for name, tc := range cases {
		src := "\nworkflows:\n  - workflowId: w\n    inputs:\n      properties:\n        " + tc.param + ": " + tc.input + "\n    steps:\n      - stepId: s\n        operationId: " + tc.op +
			"\n        parameters:\n          - {name: " + tc.param + ", in: " + tc.in + ", value: $inputs." + tc.param + "}\n"
		_, err := arazzogen.Generate("x.yaml", []byte(src), []byte(spec))
		if (err != nil) != tc.wantErr {
			t.Errorf("%s: err = %v, want error %v", name, err, tc.wantErr)
		}
		if tc.wantErr && (err == nil || !strings.Contains(err.Error(), "is a string")) {
			t.Errorf("%s: err = %v, want a message with %q", name, err, "is a string")
		}
	}
}

// inputCondition has an x-when on the first step and an onSuccess end on an input.
const inputCondition = `
workflows:
  - workflowId: w
    inputs:
      properties:
        x: {type: string}
    steps:
      - stepId: a
        operationId: op
        x-when:
          - condition: $inputs.x != null
      - stepId: b
        operationId: op
        onSuccess:
          - name: stop
            type: end
            criteria:
              - condition: $inputs.x == null
      - stepId: c
        operationId: op
`

// TestGenerateInputCondition checks x-when and an input criterion in an onSuccess end.
func TestGenerateInputCondition(t *testing.T) {
	t.Parallel()
	out, err := arazzogen.Generate("x.yaml", []byte(inputCondition), []byte(testSpec))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"if inputs[\"x\"] != nil {\n\t\t// step a\n", "if inputs[\"x\"] == nil {\n\t\t\treturn Outcome{Step: \"b\""} {
		if !strings.Contains(string(out), want) {
			t.Fatalf("output lacks %q:\n%s", want, out)
		}
	}
}

// TestGenerateRejectsBadWhen checks the x-when forms that the generator does not support.
func TestGenerateRejectsBadWhen(t *testing.T) {
	t.Parallel()
	cases := map[string]struct{ old, new, want string }{
		"last step":        {"      - stepId: c\n        operationId: op\n", "      - stepId: c\n        operationId: op\n        x-when: [{condition: $inputs.x != null}]\n", "last step"},
		"empty last step":  {"      - stepId: c\n        operationId: op\n", "      - stepId: c\n        operationId: op\n        x-when: []\n", "last step"},
		"status criterion": {"$inputs.x != null", "$statusCode == 200", "only $inputs"},
		"undeclared input": {"$inputs.x != null", "$inputs.y != null", `"y"`},
	}
	for name, tc := range cases {
		src := strings.Replace(inputCondition, tc.old, tc.new, 1)
		if _, err := arazzogen.Generate("x.yaml", []byte(src), []byte(testSpec)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", name, err, tc.want)
		}
	}
}

// TestGenerateRetryLimit checks that the retryLimit of a retry step is the default limit of the generated code.
func TestGenerateRetryLimit(t *testing.T) {
	t.Parallel()
	src := oneStep + `        onFailure:
          - name: r
            type: retry
            retryAfter: 5
            retryLimit: 8640
`
	out, err := arazzogen.Generate("x.yaml", []byte(src), []byte(testSpec))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "limit := 8640\n") {
		t.Fatalf("want limit := 8640 in:\n%s", out)
	}
}

// TestGenerateHook checks that an x-hook step calls the Go function of Env.Hooks and lists its name.
func TestGenerateHook(t *testing.T) {
	t.Parallel()
	src := `
workflows:
  - workflowId: w
    steps:
      - stepId: s
        x-hook: check
`
	out, err := arazzogen.Generate("x.yaml", []byte(src), []byte(testSpec))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`env.hook(ctx, "check")`, `var HookNames = []string{"check"}`, "func (e Env) hook("} {
		if !strings.Contains(string(out), want) {
			t.Errorf("want %q in:\n%s", want, out)
		}
	}
}

// TestGenerateWorkflowStepForwardsErrors checks that a workflow step without its own message gives the
// child's message fields.
func TestGenerateWorkflowStepForwardsErrors(t *testing.T) {
	t.Parallel()
	src := `
workflows:
  - workflowId: child
    steps:
      - stepId: c
        operationId: op
  - workflowId: parent
    steps:
      - stepId: p
        workflowId: child
`
	out, err := arazzogen.Generate("x.yaml", []byte(src), []byte(testSpec))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "NotFoundSummary: sub.NotFoundSummary") {
		t.Errorf("want the child's message fields in:\n%s", out)
	}
}
