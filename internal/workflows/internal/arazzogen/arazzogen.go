// Package arazzogen compiles Arazzo workflows into Go. It supports only the
// features that the workflows in this repo use, and it rejects all others.
package arazzogen

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"go/format"
	"maps"
	"mime"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// actionEnd is the Arazzo action type that ends a workflow.
const (
	actionEnd  = "end"
	actionGoto = "goto"
)

// Arazzo input types, used by the input structs.
const (
	typeString  = "string"
	typeInteger = "integer"
	typeObject  = "object"
)

// Kinds of spec parameters that checkParamKinds compares with the input types.
const (
	kindInteger = "integer"
	kindUUID    = "uuid"
	kindString  = "string"
	inPath      = "path"
)

// maxRetryAfter is in seconds. It keeps the delay within [time.Duration].
const maxRetryAfter = 9e9

// Each struct keeps the keys that the generator does not use in extra. rejectExtra fails on them,
// so a feature the generator does not support never compiles to code that ignores it.

type doc struct {
	Arazzo             string              `yaml:"arazzo"`
	Info               any                 `yaml:"info"`
	SourceDescriptions []sourceDescription `yaml:"sourceDescriptions"`
	Workflows          []workflow          `yaml:"workflows"`
	XSamples           map[string]any      `yaml:"x-samples"`
	Extra              map[string]any      `yaml:",inline"`
}

type sourceDescription struct {
	Name  string         `yaml:"name"`
	URL   string         `yaml:"url"`
	Type  string         `yaml:"type"`
	Extra map[string]any `yaml:",inline"`
}

type workflowInputs struct {
	Type       string               `yaml:"type"`
	Required   []string             `yaml:"required"`
	Properties map[string]inputProp `yaml:"properties"`
	Extra      map[string]any       `yaml:",inline"`
}

// inputProp is the schema of one input. GoType is the Go type of the input in its struct, from x-goType.
type inputProp struct {
	Type        string         `yaml:"type"`
	Format      string         `yaml:"format"`
	Description string         `yaml:"description"`
	GoType      string         `yaml:"x-goType"`
	Extra       map[string]any `yaml:",inline"`
}

type workflow struct {
	WorkflowID  string         `yaml:"workflowId"`
	Summary     string         `yaml:"summary"`
	Description string         `yaml:"description"`
	Inputs      workflowInputs `yaml:"inputs"`
	Steps       []step         `yaml:"steps"`
	// ReplyType is the SDK type of the reply: the body of the last step, decoded by Decode<Name>.
	ReplyType string         `yaml:"x-replyType"`
	Extra     map[string]any `yaml:",inline"`
}

type step struct {
	StepID      string `yaml:"stepId"`
	OperationID string `yaml:"operationId"`
	// ReplyJSON means a 2xx answer needs a JSON body, also for a method that the spec does not require it for.
	// A nil pointer means the key is absent.
	ReplyJSON *bool `yaml:"x-replyJSON"`
	// The messages below go to the Outcome of a failed step. NotFound is the detail of a 404 that means the resource is gone.
	ErrorSummary    string `yaml:"x-errorSummary"`
	ErrorHint       string `yaml:"x-errorHint"`
	WaitError       string `yaml:"x-waitError"`
	NotFound        string `yaml:"x-notFound"`
	NotFoundSummary string `yaml:"x-notFoundSummary"`
	WorkflowID      string `yaml:"workflowId"`
	// Hook calls the Go function of this name in Env.Hooks. The step has no operation, parameters or criteria.
	Hook            string      `yaml:"x-hook"`
	Parameters      []param     `yaml:"parameters"`
	RequestBody     *reqBody    `yaml:"requestBody"`
	SuccessCriteria []criterion `yaml:"successCriteria"`
	OnSuccess       []action    `yaml:"onSuccess"`
	OnFailure       []action    `yaml:"onFailure"`
	// When runs the step only when all its criteria hold. Else the next step runs. Arazzo 1.0 has no
	// step condition, and a goto cannot skip the first step. Only $inputs criteria are allowed.
	When  []criterion    `yaml:"x-when"`
	Extra map[string]any `yaml:",inline"`
}

type param struct {
	Name  string         `yaml:"name"`
	In    string         `yaml:"in"`
	Value string         `yaml:"value"`
	Extra map[string]any `yaml:",inline"`
}

type reqBody struct {
	ContentType string         `yaml:"contentType"`
	Payload     any            `yaml:"payload"`
	Extra       map[string]any `yaml:",inline"`
}

type criterion struct {
	Context   string         `yaml:"context"`
	Type      string         `yaml:"type"`
	Condition string         `yaml:"condition"`
	Extra     map[string]any `yaml:",inline"`
}

type action struct {
	Name         string         `yaml:"name"`
	Type         string         `yaml:"type"`
	StepID       *string        `yaml:"stepId"`
	RetryAfter   *float64       `yaml:"retryAfter"`
	RetryLimit   *int           `yaml:"retryLimit"`
	RetryTimeout *float64       `yaml:"x-retryTimeout"`
	Criteria     []criterion    `yaml:"criteria"`
	Extra        map[string]any `yaml:",inline"`
}

var (
	placeholderRe = regexp.MustCompile(`\{([^}]+)\}`)
	identRe       = regexp.MustCompile(`^[a-z][A-Za-z0-9]*$`)
	inputRe       = regexp.MustCompile(`^\$inputs\.([A-Za-z_][A-Za-z0-9_]*)$`)
	statusRe      = regexp.MustCompile(`^\$statusCode == ([1-9]\d{2})$`)
	bodyRe        = regexp.MustCompile(`^\$response\.body#(/\S*) == '([^']*)'$`)
	inputNullRe   = regexp.MustCompile(`^\$inputs\.([A-Za-z_][A-Za-z0-9_]*) (==|!=) null$`)
	digitsRe      = regexp.MustCompile(`^[0-9]+$`)
	inputNameRe   = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	msgRefRe      = regexp.MustCompile(`\{([A-Za-z_][A-Za-z0-9_]*)\}`)
	uuidRe        = regexp.MustCompile(`\buuid\.`)
	upcloudRe     = regexp.MustCompile(`\bupcloud\.`)
	goTypeRe      = regexp.MustCompile(`^(upcloud\.[A-Za-z_][A-Za-z0-9_]*|int32|int64|string)$`)
)

// runtime holds the types and helpers that every generated file needs.
const runtime = `
// Request is one API call. Method, Template and ReplyJSON come from the OpenAPI document.
// Template has a {name} for each path parameter, and Path holds their values.
// ReplyJSON is true when a 2xx answer must have a JSON body.
type Request struct {
	OperationID string
	Method      string
	Template    string
	ReplyJSON   bool
	Path        map[string]any
	Query       map[string]any
	ContentType string
	Body        any
}

// Response is the answer to one API call. Body is the decoded JSON and Raw the bytes as sent.
type Response struct {
	Status int
	Body   any
	Raw    []byte
}

// Env connects a workflow to the API and to the clock.
type Env struct {
	Call  func(ctx context.Context, req Request) (Response, error)
	Sleep func(ctx context.Context, d time.Duration) error
	// RetryLimits overrides the retryLimit of a retry step. The key is "workflowId/stepId".
	// A negative value retries until the call returns an error, such as a context end.
	RetryLimits map[string]int
	// Timeouts overrides the x-retryTimeout of a retry step. The key is "workflowId/stepId".
	Timeouts map[string]time.Duration
	// Hooks holds the Go functions that the x-hook steps call. The key is the x-hook name.
	Hooks map[string]func(ctx context.Context) error
}

// hook runs the Go function of an x-hook step. A missing function is an error.
func (e Env) hook(ctx context.Context, name string) error {
	h, ok := e.Hooks[name]
	if !ok || h == nil {
		return fmt.Errorf("hook %s is not set", name)
	}
	return h(ctx)
}

// Outcome names the step that ended a workflow, and the status and body of its response.
// Summary comes from the x-errorSummary of the step, on success too. Hint, Waiting, NotFound and NotFoundSummary come from the failed step.
// NotFound is the detail of a 404 that the step names as a missing resource.
type Outcome struct {
	Step     string
	Status   int
	Body     any
	Raw      []byte
	Success  bool
	Summary         string
	Hint            string
	Waiting         string
	NotFound        string
	NotFoundSummary string
}

// messageRe finds the {name} references of a message. Each one is replaced by the input of that name.
var messageRe = regexp.MustCompile("\\{([A-Za-z_][A-Za-z0-9_]*)\\}")

// expand returns msg with each {name} replaced by the input name. A nil input gives "".
func expand(msg string, inputs map[string]any) string {
	return messageRe.ReplaceAllStringFunc(msg, func(m string) string {
		v := inputs[m[1:len(m)-1]]
		if v == nil {
			return ""
		}
		return fmt.Sprint(v)
	})
}

// jsonNull is an explicit null in a body. omitNil keeps it.
type jsonNull struct{}

func (jsonNull) MarshalJSON() ([]byte, error) {
	return []byte("null"), nil
}

func seconds(s float64) time.Duration {
	return time.Duration(s * float64(time.Second))
}

func missingInput(name string) error {
	return fmt.Errorf("missing input %q", name)
}

// omitNil returns m without nil values, at any depth. An unset input leaves its key out of a body.
func omitNil(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		if v == nil {
			continue
		}
		if sub, ok := v.(map[string]any); ok {
			v = omitNil(sub)
		}
		out[k] = v
	}
	return out
}

func statusMatches(pattern string, status int) bool {
	ok, _ := regexp.MatchString(pattern, strconv.Itoa(status))
	return ok
}

func bodyEquals(body any, pointer, want string) bool {
	cur := body
	for _, key := range strings.Split(strings.TrimPrefix(pointer, "/"), "/") {
		m, ok := cur.(map[string]any)
		if !ok {
			return false
		}
		cur = m[key]
	}
	s, ok := cur.(string)
	return ok && s == want
}
`

// operation is the part of an OpenAPI operation that a request needs.
// replyJSON is true when a 2xx response of the operation declares a JSON body.
type operation struct {
	method    string
	template  string
	replyJSON bool
	// replyTypes are the Go names of the JSON reply types of the operation, such as ListPlans200. Nil when it has none.
	replyTypes []string
	// paramKinds maps "in name" to the kind of a spec parameter: integer, uuid or string. Other kinds are not checked.
	paramKinds map[string]string
	// bodyTypes are the Go names that the JSON request body of the operation can have. Nil when it has none.
	bodyTypes []string
}

// specDoc keeps the parts of an OpenAPI document that operations reads.
type specDoc struct {
	Paths      map[string]map[string]json.RawMessage `json:"paths"`
	Components specComponents                        `json:"components"`
}

type specComponents struct {
	Responses     map[string]json.RawMessage `json:"responses"`
	Parameters    map[string]json.RawMessage `json:"parameters"`
	Schemas       map[string]json.RawMessage `json:"schemas"`
	RequestBodies map[string]json.RawMessage `json:"requestBodies"`
}

// operations maps each operationId of an OpenAPI document to its method, path template, reply type,
// parameter kinds and body types.
func operations(spec []byte) (map[string]operation, error) {
	var doc specDoc
	if err := json.Unmarshal(spec, &doc); err != nil {
		return nil, fmt.Errorf("parse OpenAPI spec: %w", err)
	}
	ops := map[string]operation{}
	for path, item := range doc.Paths {
		for method, raw := range item {
			switch method {
			case "get", "put", "post", "delete", "patch", "head", "options", "trace":
			default:
				continue
			}
			var o struct {
				OperationID string `json:"operationId"`
			}
			if err := json.Unmarshal(raw, &o); err != nil {
				return nil, fmt.Errorf("%s %s: %w", method, path, err)
			}
			if o.OperationID == "" {
				continue
			}
			if _, dup := ops[o.OperationID]; dup {
				return nil, fmt.Errorf("operationId %q is not unique", o.OperationID)
			}
			codes, err := replyCodes(raw, doc.Components.Responses)
			if err != nil {
				return nil, fmt.Errorf("%s %s: %w", method, path, err)
			}
			var replyTypes []string
			for _, c := range codes {
				replyTypes = append(replyTypes, goName(o.OperationID)+c)
			}
			kinds, err := paramKinds(raw, item["parameters"], doc.Components)
			if err != nil {
				return nil, fmt.Errorf("%s %s: %w", method, path, err)
			}
			body, err := bodyTypes(raw, o.OperationID, doc.Components)
			if err != nil {
				return nil, fmt.Errorf("%s %s: %w", method, path, err)
			}
			ops[o.OperationID] = operation{method: strings.ToUpper(method), template: path, replyJSON: len(codes) > 0, replyTypes: replyTypes, paramKinds: kinds, bodyTypes: body}
		}
	}
	return ops, nil
}

// specResponse is a response object, or a $ref to one.
type specResponse struct {
	Ref     string                     `json:"$ref"`
	Content map[string]json.RawMessage `json:"content"`
}

// replyCodes returns the sorted 2xx response codes of an operation that declare application/json content.
// It follows local $ref links to components.responses.
func replyCodes(op json.RawMessage, components map[string]json.RawMessage) ([]string, error) {
	var o struct {
		Responses map[string]specResponse `json:"responses"`
	}
	if err := json.Unmarshal(op, &o); err != nil {
		return nil, fmt.Errorf("parse operation: %w", err)
	}
	var codes []string
	for code, r := range o.Responses {
		if len(code) != 3 || !strings.HasPrefix(code, "2") {
			continue
		}
		if r.Ref != "" {
			name, ok := strings.CutPrefix(r.Ref, "#/components/responses/")
			raw, found := components[name]
			if !ok || !found {
				return nil, fmt.Errorf("response %s: $ref %q is not in components.responses", code, r.Ref)
			}
			r = specResponse{}
			if err := json.Unmarshal(raw, &r); err != nil {
				return nil, fmt.Errorf("response %s: %w", code, err)
			}
			if r.Ref != "" {
				return nil, fmt.Errorf("response %s: a $ref to a $ref is not supported", code)
			}
		}
		for ct := range r.Content {
			if isJSONMedia(ct) {
				codes = append(codes, code)
				break
			}
		}
	}
	slices.Sort(codes)
	return codes, nil
}

// paramKinds returns the kinds of the integer, uuid and plain string parameters of an operation, keyed by "in name".
// It follows the local $ref links of parameters and schemas.
func paramKinds(op, pathParams json.RawMessage, comps specComponents) (map[string]string, error) {
	var o struct {
		Parameters []json.RawMessage `json:"parameters"`
	}
	if err := json.Unmarshal(op, &o); err != nil {
		return nil, fmt.Errorf("parse operation: %w", err)
	}
	var pathList []json.RawMessage
	if len(pathParams) > 0 {
		if err := json.Unmarshal(pathParams, &pathList); err != nil {
			return nil, fmt.Errorf("parse path item parameters: %w", err)
		}
	}
	kinds := map[string]string{}
	// The path item parameters come first, so the operation parameters override them.
	for _, list := range [][]json.RawMessage{pathList, o.Parameters} {
		if err := addParamKinds(list, comps, kinds); err != nil {
			return nil, err
		}
	}
	return kinds, nil
}

// addParamKinds sets the kind of each parameter in params, which are the parameters of an operation or a path item.
func addParamKinds(params []json.RawMessage, comps specComponents, kinds map[string]string) error {
	for _, raw := range params {
		var ref struct {
			Ref string `json:"$ref"`
		}
		if err := json.Unmarshal(raw, &ref); err != nil {
			return fmt.Errorf("parse parameter: %w", err)
		}
		if ref.Ref != "" {
			name, ok := strings.CutPrefix(ref.Ref, "#/components/parameters/")
			if !ok || comps.Parameters[name] == nil {
				return fmt.Errorf("parameter $ref %q is not in components.parameters", ref.Ref)
			}
			raw = comps.Parameters[name]
			var chained struct {
				Ref string `json:"$ref"`
			}
			if err := json.Unmarshal(raw, &chained); err != nil {
				return fmt.Errorf("parse parameter: %w", err)
			}
			if chained.Ref != "" {
				return fmt.Errorf("parameter %s: a $ref to a $ref is not supported", ref.Ref)
			}
		}
		var p struct {
			Name   string          `json:"name"`
			In     string          `json:"in"`
			Schema json.RawMessage `json:"schema"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return fmt.Errorf("parse parameter %s: %w", ref.Ref, err)
		}
		kind, err := schemaKind(p.Schema, comps.Schemas, 0)
		if err != nil {
			return fmt.Errorf("parameter %s: %w", p.Name, err)
		}
		key := p.In + " " + p.Name
		if kind == "" {
			delete(kinds, key)
		} else {
			kinds[key] = kind
		}
	}
	return nil
}

// maxRefDepth limits the $ref links that schemaKind follows.
const maxRefDepth = 8

// schemaKind returns integer for an integer schema, uuid for a uuid string, string for a plain string,
// and "" for any other schema.
// depth limits the $ref links that it follows.
func schemaKind(raw json.RawMessage, schemas map[string]json.RawMessage, depth int) (string, error) {
	if depth > maxRefDepth {
		return "", errors.New("schema $ref chain is too deep")
	}
	var s struct {
		Ref    string          `json:"$ref"`
		Type   json.RawMessage `json:"type"`
		Format string          `json:"format"`
	}
	if len(raw) == 0 {
		return "", nil
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", fmt.Errorf("parse schema: %w", err)
	}
	if s.Ref != "" {
		name, ok := strings.CutPrefix(s.Ref, "#/components/schemas/")
		if !ok || schemas[name] == nil {
			return "", fmt.Errorf("schema $ref %q is not in components.schemas", s.Ref)
		}
		return schemaKind(schemas[name], schemas, depth+1)
	}
	var typ string
	if json.Unmarshal(s.Type, &typ) != nil {
		// A type list, such as ["string","null"], has no kind here.
		return "", nil
	}
	switch {
	case typ == "integer":
		return kindInteger, nil
	case typ == typeString && s.Format == "uuid":
		return kindUUID, nil
	case typ == typeString && s.Format == "":
		return kindString, nil
	}
	return "", nil
}

// isJSONMedia reports whether a media type is application/json, with any parameters such as a charset.
func isJSONMedia(ct string) bool {
	mt, _, err := mime.ParseMediaType(ct)
	return err == nil && mt == "application/json"
}

// bodyTypes returns the Go names that the JSON request body of an operation can have: the
// <Operation>JSONRequestBody alias and the Go name of the body schema. It returns nil for no JSON body.
func bodyTypes(op json.RawMessage, opID string, comps specComponents) ([]string, error) {
	var o struct {
		RequestBody json.RawMessage `json:"requestBody"`
	}
	if err := json.Unmarshal(op, &o); err != nil {
		return nil, fmt.Errorf("parse operation: %w", err)
	}
	if len(o.RequestBody) == 0 {
		return nil, nil
	}
	rb, err := resolveRequestBody(o.RequestBody, comps)
	if err != nil {
		return nil, err
	}
	var names []string
	for ct, c := range rb.Content {
		if !isJSONMedia(ct) {
			continue
		}
		names = append(names, goName(opID)+"JSONRequestBody")
		if s, ok := strings.CutPrefix(c.Schema.Ref, "#/components/schemas/"); ok && s != "" {
			names = append(names, goName(s))
		}
	}
	return names, nil
}

// specRequestBody is a request body object, or a $ref to one.
type specRequestBody struct {
	Ref     string                   `json:"$ref"`
	Content map[string]specMediaType `json:"content"`
}

// specMediaType is the content of one media type of a request body.
type specMediaType struct {
	Schema specRef `json:"schema"`
}

// specRef is a $ref to a schema.
type specRef struct {
	Ref string `json:"$ref"`
}

// resolveRequestBody follows the local $ref of a request body to components.requestBodies.
func resolveRequestBody(raw json.RawMessage, comps specComponents) (specRequestBody, error) {
	var rb specRequestBody
	if err := json.Unmarshal(raw, &rb); err != nil {
		return rb, fmt.Errorf("parse requestBody: %w", err)
	}
	if rb.Ref == "" {
		return rb, nil
	}
	name, ok := strings.CutPrefix(rb.Ref, "#/components/requestBodies/")
	if !ok || comps.RequestBodies[name] == nil {
		return rb, fmt.Errorf("requestBody $ref %q is not in components.requestBodies", rb.Ref)
	}
	var out specRequestBody
	if err := json.Unmarshal(comps.RequestBodies[name], &out); err != nil {
		return out, fmt.Errorf("parse requestBody %s: %w", rb.Ref, err)
	}
	if out.Ref != "" {
		return out, fmt.Errorf("requestBody %s: a $ref to a $ref is not supported", rb.Ref)
	}
	return out, nil
}

// checkBodyType rejects a step whose body input has an SDK type that the operation does not take.
func checkBodyType(w workflow, st step, op operation) error {
	if st.RequestBody == nil {
		return nil
	}
	if ct := st.RequestBody.ContentType; ct != "" && !isJSONMedia(ct) {
		return nil
	}
	payload, ok := st.RequestBody.Payload.(string)
	if !ok {
		return nil
	}
	m := inputRe.FindStringSubmatch(payload)
	if m == nil {
		return nil
	}
	prop, has := w.Inputs.Properties[m[1]]
	if !has {
		return nil
	}
	goType, err := inputType(m[1], prop)
	if err != nil {
		return nil
	}
	name, isSDK := strings.CutPrefix(goType, "upcloud.")
	if !isSDK {
		return nil
	}
	if len(op.bodyTypes) == 0 {
		return fmt.Errorf("body input %s is %s, but the operation takes no JSON body", m[1], goType)
	}
	if !slices.Contains(op.bodyTypes, name) {
		return fmt.Errorf("body input %s is %s, but the operation takes %s", m[1], goType, strings.Join(op.bodyTypes, " or "))
	}
	return nil
}

// checkReplyType rejects an x-replyType that the last step of the workflow does not reply with.
func checkReplyType(w workflow, ops map[string]operation) error {
	if w.ReplyType == "" {
		return nil
	}
	if len(w.Steps) == 0 {
		return errors.New("x-replyType needs steps")
	}
	for _, st := range w.Steps[:len(w.Steps)-1] {
		if len(st.OnSuccess) > 0 {
			return errors.New("x-replyType: an earlier step with onSuccess could end the workflow early, so its body would be decoded")
		}
	}
	last := w.Steps[len(w.Steps)-1]
	op, ok := ops[last.OperationID]
	if !ok || last.WorkflowID != "" {
		return errors.New("x-replyType needs a last step that calls an operation")
	}
	name, isSDK := strings.CutPrefix(w.ReplyType, "upcloud.")
	if !isSDK || !slices.Contains(op.replyTypes, name) {
		return fmt.Errorf("x-replyType %s: the operation %s replies %v", w.ReplyType, last.OperationID, op.replyTypes)
	}
	if len(name) < 3 || strings.Trim(name[len(name)-3:], "0123456789") != "" {
		return fmt.Errorf("x-replyType %s: the status is not a number", w.ReplyType)
	}
	return nil
}

// emitReply writes the Decode function of a workflow with an x-replyType. It decodes the body of the last step.
func emitReply(b *bytes.Buffer, w workflow) {
	if w.ReplyType == "" {
		return
	}
	// checkReplyType has checked that the type ends with the 2xx status code of the reply.
	code := w.ReplyType[len(w.ReplyType)-3:]
	name := "Decode" + goName(w.WorkflowID)
	fmt.Fprintf(b, "// %s decodes the reply of the %s workflow into the SDK type. It rejects any other status.\nfunc %s(out Outcome) (%s, error) {\n\tvar v %s\n\tif out.Status != %s {\n\t\treturn v, fmt.Errorf(\"reply status %%d, want %s\", out.Status)\n\t}\n\terr := json.Unmarshal(out.Raw, &v)\n\treturn v, err\n}\n\n",
		name, w.WorkflowID, name, w.ReplyType, w.ReplyType, code, code)
}

// checkOperations rejects a step with an unknown operationId, or with path parameters that do not match its path.
func checkOperations(workflows []workflow, ops map[string]operation) error {
	for _, w := range workflows {
		for _, st := range w.Steps {
			if st.OperationID == "" {
				continue
			}
			op, ok := ops[st.OperationID]
			if !ok {
				return fmt.Errorf("workflow %s: operationId %q is not in the spec", w.WorkflowID, st.OperationID)
			}
			if err := checkBodyType(w, st, op); err != nil {
				return fmt.Errorf("workflow %s: step %s: %w", w.WorkflowID, st.StepID, err)
			}
			if err := checkParamKinds(w, st, op); err != nil {
				return fmt.Errorf("workflow %s: step %s: %w", w.WorkflowID, st.StepID, err)
			}
			if err := checkPath(st, op); err != nil {
				return fmt.Errorf("workflow %s: step %s: %w", w.WorkflowID, st.StepID, err)
			}
		}
		if err := checkReplyType(w, ops); err != nil {
			return fmt.Errorf("workflow %s: %w", w.WorkflowID, err)
		}
	}
	return nil
}

// checkParamKinds rejects a step that binds an input to a parameter of another kind. An integer parameter
// needs an int32 or int64 input, a uuid parameter needs a [uuid.UUID] input, and a plain path parameter
// takes no SDK object input. A schema without a plain type, such as a oneOf, is not checked.
func checkParamKinds(w workflow, st step, op operation) error {
	for _, p := range st.Parameters {
		m := inputRe.FindStringSubmatch(p.Value)
		if m == nil {
			continue
		}
		kind, ok := op.paramKinds[p.In+" "+p.Name]
		prop, has := w.Inputs.Properties[m[1]]
		if !ok || !has {
			continue
		}
		goType, err := inputType(m[1], prop)
		if err != nil {
			continue
		}
		switch kind {
		case kindInteger:
			if goType != "int32" && goType != "int64" {
				return fmt.Errorf("parameter %s is an integer, input %s is %s", p.Name, m[1], goType)
			}
		case kindUUID:
			if goType != "uuid.UUID" {
				return fmt.Errorf("parameter %s is a uuid, input %s is %s", p.Name, m[1], goType)
			}
		case kindString:
			// A query parameter can take an SDK enum type, which serializes as a string.
			if p.In == inPath && prop.Type == typeObject && strings.HasPrefix(goType, "upcloud.") {
				return fmt.Errorf("parameter %s is a string, input %s is %s", p.Name, m[1], goType)
			}
		}
	}
	return nil
}

// checkPath rejects a path parameter that the path template does not have, and a placeholder that no parameter sets.
func checkPath(st step, op operation) error {
	names := map[string]bool{}
	for _, p := range st.Parameters {
		if p.In == inPath {
			names[p.Name] = true
			if !strings.Contains(op.template, "{"+p.Name+"}") {
				return fmt.Errorf("path parameter %s is not in %s", p.Name, op.template)
			}
		}
	}
	for _, m := range placeholderRe.FindAllStringSubmatch(op.template, -1) {
		if !names[m[1]] {
			return fmt.Errorf("path parameter %s of %s is not set", m[1], op.template)
		}
	}
	return nil
}

// Generate returns the Go source for the workflows in src. source names the input file in the output.
// spec is the OpenAPI document of the API that the workflows call.
func Generate(source string, src, spec []byte) ([]byte, error) {
	return generateFile(source, src, spec, fullFile)
}

// fileMode says whether a generated file holds the runtime.
type fileMode int

const (
	fullFile   fileMode = iota // the file holds the runtime and HookNames
	sharedFile                 // another file of the package holds them
)

// GenerateShared is Generate for a second workflows file of the package. It leaves out the runtime
// and HookNames, which the first file defines, and imports only the packages that the file uses.
// The workflows of a shared file must not have x-hook steps.
func GenerateShared(source string, src, spec []byte) ([]byte, error) {
	return generateFile(source, src, spec, sharedFile)
}

// generateFile is Generate. A shared file leaves out the runtime and HookNames, see GenerateShared.
func generateFile(source string, src, spec []byte, mode fileMode) ([]byte, error) {
	shared := mode == sharedFile
	var d doc
	if err := yaml.Unmarshal(src, &d); err != nil {
		return nil, fmt.Errorf("parse %s: %w", source, err)
	}
	if err := rejectDocExtra(d); err != nil {
		return nil, err
	}
	if len(d.Workflows) == 0 {
		return nil, fmt.Errorf("%s: no workflows", source)
	}
	known, ops, err := checkDoc(d, spec)
	if err != nil {
		return nil, err
	}
	var inputs bytes.Buffer
	if err := emitAllInputs(&inputs, d.Workflows); err != nil {
		return nil, err
	}
	third := inputImports(inputs.Bytes())
	var body bytes.Buffer
	if !shared {
		body.WriteString(runtime)
	} else if hooks := hookNames(d.Workflows); len(hooks) > 0 {
		return nil, fmt.Errorf("%s: a shared workflows file cannot have x-hook steps: %v", source, hooks)
	}
	body.Write(inputs.Bytes())
	if err := emitWorkflows(&body, source, d.Workflows, known, ops); err != nil {
		return nil, err
	}
	if !shared {
		body.WriteString(hookList(d.Workflows))
	}
	std := stdImports(inputs.Bytes())
	if shared {
		std = usedImports(std, body.Bytes())
	}
	var b bytes.Buffer
	b.WriteString(header(source, std, third))
	b.Write(body.Bytes())
	return formatCode(b.Bytes())
}

// emitAllInputs writes the reply and the inputs type of each workflow.
func emitAllInputs(inputs *bytes.Buffer, ws []workflow) error {
	for _, w := range ws {
		if err := checkInputRefs(w); err != nil {
			return fmt.Errorf("workflow %s: %w", w.WorkflowID, err)
		}
		emitReply(inputs, w)
		if err := emitInputs(inputs, w); err != nil {
			return fmt.Errorf("workflow %s: %w", w.WorkflowID, err)
		}
	}
	return nil
}

// checkDoc checks the workflows of d against spec. It returns the workflow IDs and the operations.
func checkDoc(d doc, spec []byte) (map[string]bool, map[string]operation, error) {
	known, err := workflowIDs(d.Workflows)
	if err != nil {
		return nil, nil, err
	}
	if err := checkWorkflows(d.Workflows); err != nil {
		return nil, nil, err
	}
	ops, err := operations(spec)
	if err != nil {
		return nil, nil, err
	}
	return known, ops, checkOperations(d.Workflows, ops)
}

// usedImports returns the standard packages of std that src refers to, such as fmt in [fmt.Errorf].
func usedImports(std []string, src []byte) []string {
	var out []string
	for _, p := range std {
		name := p[strings.LastIndex(p, "/")+1:]
		if regexp.MustCompile(`\b` + name + `\.`).Match(src) {
			out = append(out, p)
		}
	}
	return out
}

// rejectDocExtra fails on a key that the generator does not use, in the document or a source description.
func rejectDocExtra(d doc) error {
	if err := rejectExtra("document", d.Extra); err != nil {
		return err
	}
	for _, sd := range d.SourceDescriptions {
		if err := rejectExtra("sourceDescription "+sd.Name, sd.Extra); err != nil {
			return err
		}
	}
	return nil
}

// workflowIDs returns the workflowIds as a set. It fails on a name that is not a Go name, or a repeated one.
func workflowIDs(ws []workflow) (map[string]bool, error) {
	known := map[string]bool{}
	for _, w := range ws {
		if !identRe.MatchString(w.WorkflowID) {
			return nil, fmt.Errorf("workflowId %q is not a Go name", w.WorkflowID)
		}
		if known[w.WorkflowID] {
			return nil, fmt.Errorf("workflowId %q repeats", w.WorkflowID)
		}
		known[w.WorkflowID] = true
	}
	return known, nil
}

// formatCode formats the generated source with gofmt rules.
func formatCode(src []byte) ([]byte, error) {
	code, err := format.Source(src)
	if err != nil {
		return nil, fmt.Errorf("format generated code: %w", err)
	}
	return code, nil
}

// header returns the package clause and the import block of the generated file. The standard
// packages and the third-party packages are in separate groups.
func header(source string, std, third []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "// Code generated by arazzogen from %s. DO NOT EDIT.\n\npackage workflows\n\nimport (\n", source)
	for _, p := range std {
		fmt.Fprintf(&b, "\t%q\n", p)
	}
	if len(std) > 0 && len(third) > 0 {
		b.WriteString("\n")
	}
	for _, p := range third {
		fmt.Fprintf(&b, "\t%q\n", p)
	}
	b.WriteString(")\n")
	return b.String()
}

// stdImports returns the standard packages that a workflows file with these inputs uses.
func stdImports(inputs []byte) []string {
	std := []string{"context", "fmt", "regexp", "strconv", "strings", "time"}
	if bytes.Contains(inputs, []byte("json.Unmarshal")) {
		std = append(std, "encoding/json")
	}
	return std
}

// inputImports returns the third-party packages that the input structs use. The uuid and upcloud
// packages are imported only when the input structs use them.
func inputImports(inputs []byte) []string {
	var third []string
	if uuidRe.Match(inputs) {
		third = append(third, "github.com/google/uuid")
	}
	if upcloudRe.Match(inputs) {
		third = append(third, "github.com/UpCloudLtd/upcloud-go-api/v9/pkg/upcloud")
	}
	return third
}

// hookNames returns the sorted, unique x-hook names of the workflows.
func hookNames(ws []workflow) []string {
	hooks := map[string]bool{}
	for _, w := range ws {
		for _, st := range w.Steps {
			if st.Hook != "" {
				hooks[st.Hook] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(hooks))
}

// emitWorkflows writes each workflow.
func emitWorkflows(b *bytes.Buffer, source string, ws []workflow, known map[string]bool, ops map[string]operation) error {
	if err := checkHookRetries(ws); err != nil {
		return err
	}
	for _, w := range ws {
		if err := emitWorkflow(b, source, w, known, ops); err != nil {
			return fmt.Errorf("workflow %s: %w", w.WorkflowID, err)
		}
	}
	return nil
}

// checkHookRetries rejects a retry on a workflow call that can run an x-hook step. A retry would run the
// hook again, and a hook has no retry of its own.
func checkHookRetries(ws []workflow) error {
	byID := map[string]workflow{}
	for _, w := range ws {
		byID[w.WorkflowID] = w
	}
	var reaches func(id string, seen map[string]bool) bool
	reaches = func(id string, seen map[string]bool) bool {
		if seen[id] {
			return false
		}
		seen[id] = true
		for _, st := range byID[id].Steps {
			if st.Hook != "" || (st.WorkflowID != "" && reaches(st.WorkflowID, seen)) {
				return true
			}
		}
		return false
	}
	for _, w := range ws {
		for _, st := range w.Steps {
			retry, err := retryOf(st)
			if err != nil {
				return fmt.Errorf("workflow %s: step %s: %w", w.WorkflowID, st.StepID, err)
			}
			if retry != nil && st.WorkflowID != "" && reaches(st.WorkflowID, map[string]bool{}) {
				return fmt.Errorf("workflow %s: step %s: a retry cannot call workflow %s, which runs an x-hook", w.WorkflowID, st.StepID, st.WorkflowID)
			}
		}
	}
	return nil
}

// hookList returns the Go declaration of HookNames, the x-hook names of the workflows.
func hookList(ws []workflow) string {
	return fmt.Sprintf("// HookNames lists the x-hook names of the workflows, for the Go code that sets Env.Hooks.\nvar HookNames = []string{%s}\n",
		strings.Join(quoteAll(hookNames(ws)), ", "))
}

// quoteAll returns each name as a Go string literal.
func quoteAll(names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = strconv.Quote(n)
	}
	return out
}

// rejectExtra fails when a key is present that the generator does not support.
func rejectExtra(where string, extra map[string]any) error {
	if len(extra) == 0 {
		return nil
	}
	keys := make([]string, 0, len(extra))
	for k := range extra {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return fmt.Errorf("%s: keys %q not supported", where, keys)
}

// checkCycles rejects workflows that call themselves, directly or through other workflows.
func checkCycles(workflows []workflow) error {
	calls := map[string][]string{}
	for _, w := range workflows {
		for _, st := range w.Steps {
			if st.WorkflowID != "" {
				calls[w.WorkflowID] = append(calls[w.WorkflowID], st.WorkflowID)
			}
		}
	}
	done := map[string]bool{}
	var visit func(id string, path []string) error
	visit = func(id string, path []string) error {
		if slices.Contains(path, id) {
			return fmt.Errorf("workflow cycle: %s", strings.Join(append(path, id), " -> "))
		}
		if done[id] {
			return nil
		}
		for _, next := range calls[id] {
			if err := visit(next, append(slices.Clone(path), id)); err != nil {
				return err
			}
		}
		done[id] = true
		return nil
	}
	for _, w := range workflows {
		if err := visit(w.WorkflowID, nil); err != nil {
			return err
		}
	}
	return nil
}

// checkInputRefs rejects a step that reads an input with no property. Map could not supply its value.
func checkInputRefs(w workflow) error {
	for _, st := range w.Steps {
		vals := make([]any, 0, len(st.Parameters)+1)
		for _, p := range st.Parameters {
			vals = append(vals, p.Value)
		}
		if st.RequestBody != nil {
			vals = append(vals, st.RequestBody.Payload)
		}
		for _, c := range criteriaOf(st) {
			if m := inputNullRe.FindStringSubmatch(c.Condition); m != nil {
				vals = append(vals, "$inputs."+m[1])
			}
		}
		for _, v := range vals {
			if err := checkRefs(v, w.Inputs.Properties); err != nil {
				return err
			}
		}
		for _, msg := range []string{st.ErrorSummary, st.ErrorHint, st.WaitError, st.NotFound, st.NotFoundSummary} {
			for _, m := range msgRefRe.FindAllStringSubmatch(msg, -1) {
				if _, ok := w.Inputs.Properties[m[1]]; !ok {
					return fmt.Errorf("message names input %q with no property", m[1])
				}
			}
		}
	}
	return nil
}

// criteriaOf returns every criterion of a step: success, x-when and the action criteria.
func criteriaOf(st step) []criterion {
	cs := slices.Concat(st.SuccessCriteria, st.When)
	for _, a := range slices.Concat(st.OnSuccess, st.OnFailure) {
		cs = append(cs, a.Criteria...)
	}
	return cs
}

// checkWorkflows runs the checks that span all workflows.
func checkWorkflows(workflows []workflow) error {
	if err := checkNames(workflows); err != nil {
		return err
	}
	return checkCycles(workflows)
}

// checkNames rejects a generated name that two workflows would both declare: a workflow function, an input struct or a decode function.
func checkNames(workflows []workflow) error {
	// used maps each top-level name to the workflow that declares it.
	used := map[string]string{"HookNames": "the generated code"}
	claim := func(name, id string) error {
		if other, ok := used[name]; ok {
			return fmt.Errorf("workflow %s: name %s repeats, declared by %s", id, name, other)
		}
		used[name] = id
		return nil
	}
	for _, w := range workflows {
		if err := claim(goName(w.WorkflowID), w.WorkflowID); err != nil {
			return err
		}
	}
	for _, w := range workflows {
		if len(w.Inputs.Properties) > 0 {
			if err := claim(goName(w.WorkflowID)+"Inputs", w.WorkflowID); err != nil {
				return err
			}
		}
		if w.ReplyType != "" {
			if err := claim("Decode"+goName(w.WorkflowID), w.WorkflowID); err != nil {
				return err
			}
		}
	}
	return nil
}

// checkRefs checks each $inputs reference in v, which is a value of a step.
func checkRefs(v any, props map[string]inputProp) error {
	switch x := v.(type) {
	case string:
		if m := inputRe.FindStringSubmatch(x); m != nil {
			if _, ok := props[m[1]]; !ok {
				return fmt.Errorf("input %q is read but has no property", m[1])
			}
		}
	case map[string]any:
		for _, e := range x {
			if err := checkRefs(e, props); err != nil {
				return err
			}
		}
	case []any:
		for _, e := range x {
			if err := checkRefs(e, props); err != nil {
				return err
			}
		}
	}
	return nil
}

// emitInputs writes the input struct of a workflow and its Map method. A workflow with no inputs gets no struct.
// An optional input is a pointer: Map leaves it out when it is nil.
func emitInputs(b *bytes.Buffer, w workflow) error {
	if err := rejectExtra("workflow inputs", w.Inputs.Extra); err != nil {
		return err
	}
	if w.Inputs.Type != "" && w.Inputs.Type != typeObject {
		return fmt.Errorf("inputs type %q: only object is supported", w.Inputs.Type)
	}
	if len(w.Inputs.Properties) == 0 && len(w.Inputs.Required) == 0 {
		return nil
	}
	names := slices.Sorted(maps.Keys(w.Inputs.Properties))
	for _, r := range w.Inputs.Required {
		if _, ok := w.Inputs.Properties[r]; !ok {
			return fmt.Errorf("required input %q has no property", r)
		}
	}
	var fields []inputField
	seenField := map[string]bool{}
	for _, n := range names {
		p := w.Inputs.Properties[n]
		if !inputNameRe.MatchString(n) {
			return fmt.Errorf("input %q is not a name", n)
		}
		if err := rejectExtra("input "+n, p.Extra); err != nil {
			return err
		}
		typ, err := inputType(n, p)
		if err != nil {
			return err
		}
		f := fieldName(n)
		if seenField[f] || f == "Map" {
			return fmt.Errorf("input %q: field %s repeats or is reserved", n, f)
		}
		seenField[f] = true
		fields = append(fields, inputField{f, typ, slices.Contains(w.Inputs.Required, n)})
	}
	name := goName(w.WorkflowID) + "Inputs"
	fmt.Fprintf(b, "// %s holds the inputs of the %s workflow.\ntype %s struct {\n", name, w.WorkflowID, name)
	for _, f := range fields {
		t := f.typ
		if !f.required {
			t = "*" + t
		}
		fmt.Fprintf(b, "\t%s %s\n", f.name, t)
	}
	b.WriteString("}\n\n")
	emitMap(b, w.WorkflowID, name, names, fields)
	return nil
}

// inputField is one input of an input struct: its Go field name and type, and whether it is required.
type inputField struct {
	name, typ string
	required  bool
}

// emitMap writes the Map method of an input struct. names are the input names, in the order of fields.
func emitMap(b *bytes.Buffer, workflowID, name string, names []string, fields []inputField) {
	fmt.Fprintf(b, "// Map returns the inputs as the %s workflow reads them. An unset optional input is left out.\n", workflowID)
	fmt.Fprintf(b, "func (in %s) Map() map[string]any {\n\tm := map[string]any{", name)
	for i, f := range fields {
		if f.required {
			fmt.Fprintf(b, "%q: in.%s, ", names[i], f.name)
		}
	}
	b.WriteString("}\n")
	for i, f := range fields {
		if !f.required {
			fmt.Fprintf(b, "\tif in.%s != nil {\n\t\tm[%q] = *in.%s\n\t}\n", f.name, names[i], f.name)
		}
	}
	b.WriteString("\treturn m\n}\n\n")
}

// inputType returns the Go type of an input. x-goType sets it. Without it, a string is a string or a uuid,
// an integer is an int64, and an object has no type.
func inputType(name string, p inputProp) (string, error) {
	switch {
	case p.GoType != "":
		if !goTypeRe.MatchString(p.GoType) {
			return "", fmt.Errorf("input %s: x-goType %q is not a supported Go type", name, p.GoType)
		}
		return p.GoType, nil
	case p.Type == typeString && p.Format == "uuid":
		return "uuid.UUID", nil
	case p.Type == typeString && p.Format == "":
		return typeString, nil
	case p.Type == typeInteger && p.Format == "":
		return "int64", nil
	case p.Type == typeObject:
		return "", fmt.Errorf("input %s: an object needs x-goType", name)
	}
	return "", fmt.Errorf("input %s: unsupported type %q format %q", name, p.Type, p.Format)
}

// fieldName converts an input name such as server_uuid to a Go field name such as ServerUuid.
func fieldName(name string) string {
	var b strings.Builder
	for part := range strings.SplitSeq(name, "_") {
		if part != "" {
			b.WriteString(strings.ToUpper(part[:1]) + part[1:])
		}
	}
	return b.String()
}

// goName returns the exported Go function name of a workflow.
func goName(workflowID string) string {
	return strings.ToUpper(workflowID[:1]) + workflowID[1:]
}

func emitWorkflow(b *bytes.Buffer, source string, w workflow, known map[string]bool, ops map[string]operation) error {
	if len(w.Steps) == 0 {
		return errors.New("no steps")
	}
	if err := rejectExtra("workflow", w.Extra); err != nil {
		return err
	}
	body, inputs, err := emitSteps(w, known, ops)
	if err != nil {
		return err
	}
	required := map[string]bool{}
	for _, in := range w.Inputs.Required {
		required[in] = true
	}
	fmt.Fprintf(b, "// %s runs the %s workflow from %s.\n", goName(w.WorkflowID), w.WorkflowID, source)
	fmt.Fprintf(b, "func %s(ctx context.Context, env Env, inputs map[string]any) (Outcome, error) {\n", goName(w.WorkflowID))
	names := make([]string, 0, len(inputs))
	for in := range inputs {
		names = append(names, in)
	}
	slices.Sort(names)
	for _, in := range names {
		if !required[in] {
			continue
		}
		fmt.Fprintf(b, "if inputs[%q] == nil { return Outcome{}, missingInput(%q) }\n", in, in)
	}
	b.Write(body.Bytes())
	b.WriteString("}\n\n")
	return nil
}

// emitSteps writes the steps of w in order, with their labels and x-when conditions. It returns the code
// and the inputs that the steps use.
func emitSteps(w workflow, known map[string]bool, ops map[string]operation) (bytes.Buffer, map[string]bool, error) {
	var body bytes.Buffer
	labels, err := gotoLabels(w)
	if err != nil {
		return body, nil, err
	}
	inputs := map[string]bool{}
	last := len(w.Steps) - 1
	for i, st := range w.Steps {
		if l, ok := labels[st.StepID]; ok {
			fmt.Fprintf(&body, "%s:\n", l)
		}
		after := ""
		if i == last {
			after = fmt.Sprintf("return Outcome{Step: %q, Status: resp.Status, Body: resp.Body, Raw: resp.Raw, Success: true%s}, nil\n", st.StepID, summaryField(st))
		}
		when, err := whenOf(st)
		if err == nil && st.When != nil && i == last {
			err = errors.New("x-when on the last step: use an onSuccess end on the step before")
		}
		if err != nil {
			return body, nil, fmt.Errorf("step %s: %w", st.StepID, err)
		}
		if when != "" {
			fmt.Fprintf(&body, "if %s {\n", when)
		}
		if err := emitStep(&body, w.WorkflowID, st, inputs, known, ops, after, labels); err != nil {
			return body, nil, fmt.Errorf("step %s: %w", st.StepID, err)
		}
		if when != "" {
			body.WriteString("}\n")
		}
	}
	return body, inputs, nil
}

// gotoLabels checks the goto actions of w. Each goto must name a later step of w, so a goto cannot loop.
// It returns the Go label of each target step.
// shortcut: a goto can only skip forward; Arazzo has no loops, so a backward goto is rejected. Upgrade when a
// workflow needs a loop.
func gotoLabels(w workflow) (map[string]string, error) {
	index := map[string]int{}
	for i, st := range w.Steps {
		if _, dup := index[st.StepID]; dup {
			return nil, fmt.Errorf("stepId %s is not unique", st.StepID)
		}
		index[st.StepID] = i
	}
	labels := map[string]string{}
	for i, st := range w.Steps {
		for _, a := range slices.Concat(st.OnSuccess, st.OnFailure) {
			if a.Type != actionGoto {
				if a.StepID != nil {
					return nil, fmt.Errorf("step %s: %s %s has stepId, only goto takes it", st.StepID, a.Type, a.Name)
				}
				continue
			}
			if a.StepID == nil {
				return nil, fmt.Errorf("step %s: goto %s needs stepId", st.StepID, a.Name)
			}
			target := *a.StepID
			j, ok := index[target]
			switch {
			case !ok:
				return nil, fmt.Errorf("step %s: goto %s: no such step", st.StepID, target)
			case j <= i:
				return nil, fmt.Errorf("step %s: goto %s must name a later step", st.StepID, target)
			}
			labels[target] = fmt.Sprintf("s%d", j)
		}
	}
	return labels, nil
}

// whenOf returns the condition of a step with x-when, or "". The caller rejects it on the last
// step: the workflow would have no outcome when that step is skipped.
func whenOf(st step) (string, error) {
	if len(st.When) == 0 {
		return "", nil
	}
	for _, c := range st.When {
		if !inputNullRe.MatchString(c.Condition) || c.Context != "" || c.Type != "" {
			return "", fmt.Errorf("x-when %q: only $inputs.NAME == null or != null is supported", c.Condition)
		}
	}
	return allOf(st.When)
}

// checkStep rejects a step that has no id, names both or neither target, or names an unknown workflow.
func checkStep(st step, known map[string]bool) error {
	if st.StepID == "" {
		return errors.New("stepId is required")
	}
	kinds := 0
	for _, set := range []bool{st.OperationID != "", st.WorkflowID != "", st.Hook != ""} {
		if set {
			kinds++
		}
	}
	if kinds != 1 {
		return errors.New("set exactly one of operationId, workflowId and x-hook")
	}
	if st.Hook != "" && (len(st.Parameters) > 0 || st.RequestBody != nil || len(st.SuccessCriteria) > 0 || len(st.OnFailure) > 0 || st.ReplyJSON != nil) {
		return errors.New("x-hook takes no parameters, requestBody, successCriteria, onFailure or x-replyJSON")
	}
	if err := rejectExtra("step", st.Extra); err != nil {
		return err
	}
	if st.WorkflowID != "" && !known[st.WorkflowID] {
		return fmt.Errorf("workflowId %q is not in this file", st.WorkflowID)
	}
	return nil
}

// callContext returns the context name of a call, and the code that makes it. A retry with x-retryTimeout
// calls with the budget context.
func callContext(retry *action, key string) (ctxName, prelude string) {
	if retry != nil && retry.RetryTimeout != nil {
		return "budget", budgetPrelude(*retry.RetryTimeout, key)
	}
	return "ctx", ""
}

// budgetPrelude starts the budget of a retry step. The budget ends the retries, as retry.On does.
// Its last response is then the result.
func budgetPrelude(seconds float64, key string) string {
	return fmt.Sprintf("timeout := seconds(%v)\nif d, ok := env.Timeouts[%q]; ok {\ntimeout = d\n}\nbudget, cancel := context.WithTimeout(ctx, timeout)\ndefer cancel()\n", seconds, key)
}

// msgLit returns the Go expression of a message. A message with {name} references expands them from inputs.
func msgLit(msg string) string {
	if strings.Contains(msg, "{") {
		return fmt.Sprintf("expand(%q, inputs)", msg)
	}
	return strconv.Quote(msg)
}

// summaryField returns the Outcome field that holds the summary of a step, as a literal suffix.
// A successful outcome keeps it too, so a caller can name a decode error with it.
func summaryField(st step) string {
	if st.ErrorSummary == "" {
		return ""
	}
	return ", Summary: " + msgLit(st.ErrorSummary)
}

// messageFields returns the Outcome fields that hold the messages of a failed step, as a literal suffix.
func messageFields(st step) string {
	var b strings.Builder
	if st.ErrorSummary != "" {
		b.WriteString(", Summary: " + msgLit(st.ErrorSummary))
	}
	if st.ErrorHint != "" {
		b.WriteString(", Hint: " + msgLit(st.ErrorHint))
	}
	if st.WaitError != "" {
		b.WriteString(", Waiting: " + msgLit(st.WaitError))
	}
	if st.NotFound != "" {
		b.WriteString(", NotFound: " + msgLit(st.NotFound))
	}
	if st.NotFoundSummary != "" {
		b.WriteString(", NotFoundSummary: " + msgLit(st.NotFoundSummary))
	}
	return b.String()
}

// stepFields returns the message fields of a failed step, with the child's messages for a workflow step.
func stepFields(st step) string {
	if st.WorkflowID != "" {
		return childMessageFields(st)
	}
	return messageFields(st)
}

// childMessageFields is messageFields for a workflow step. A message that the step does not set comes from
// the sub workflow, so the caller gets the child's error text.
func childMessageFields(st step) string {
	var b strings.Builder
	for _, f := range []struct{ name, parent string }{
		{"Summary", st.ErrorSummary},
		{"Hint", st.ErrorHint},
		{"Waiting", st.WaitError},
		{"NotFound", st.NotFound},
		{"NotFoundSummary", st.NotFoundSummary},
	} {
		if f.parent != "" {
			fmt.Fprintf(&b, ", %s: %s", f.name, msgLit(f.parent))
		} else {
			fmt.Fprintf(&b, ", %s: sub.%s", f.name, f.name)
		}
	}
	return b.String()
}

// successOf returns the success check of a step. A workflow step without criteria succeeds when its workflow does.
func successOf(st step) (string, error) {
	if st.WorkflowID != "" && len(st.SuccessCriteria) == 0 {
		return "sub.Success", nil
	}
	return allOf(st.SuccessCriteria)
}

// emitStep writes one step as a block. A step with a retry action loops until its success criteria pass.
// after is the code that ends the block when no success action fires.
func emitStep(b *bytes.Buffer, wfID string, st step, inputs, known map[string]bool, ops map[string]operation, after string, labels map[string]string) error {
	if err := checkStep(st, known); err != nil {
		return err
	}
	success, err := successOf(st)
	if err != nil {
		return err
	}
	retry, err := retryOf(st)
	if err != nil {
		return err
	}
	key := wfID + "/" + st.StepID
	ctxName, prelude := callContext(retry, key)
	decl, call, err := callFor(st, inputs, ops, ctxName)
	if err != nil {
		return err
	}
	fields := stepFields(st)
	callErr := fmt.Sprintf("if err != nil { return Outcome{Step: %q%s}, err }\n", st.StepID, fields)
	failOut := fmt.Sprintf("return Outcome{Step: %q, Status: resp.Status, Body: resp.Body, Raw: resp.Raw%s}, nil\n", st.StepID, fields)
	fmt.Fprintf(b, "// step %s\n{\nvar resp Response\nvar err error\n%s%s", st.StepID, decl, prelude)
	switch {
	case retry == nil:
		b.WriteString(call + callErr)
		fmt.Fprintf(b, "if !(%s) {\n", success)
		if err := emitFailure(b, st, nil, failOut); err != nil {
			return err
		}
		b.WriteString(failOut + "}\n")
	case retry.RetryTimeout != nil:
		b.WriteString("for {\n" + call + callErr)
		if err := emitRetryTail(b, st, retry, success, failOut); err != nil {
			return err
		}
	default:
		fmt.Fprintf(b, "limit := %d\nif n, ok := env.RetryLimits[%q]; ok { limit = n }\n", *retry.RetryLimit, key)
		b.WriteString("for attempt := 0; ; attempt++ {\n" + call + callErr)
		if err := emitRetryTail(b, st, retry, success, failOut); err != nil {
			return err
		}
	}
	if retry != nil && retry.RetryTimeout != nil {
		b.WriteString("cancel()\n")
	}
	if err := emitSuccess(b, st, after, labels); err != nil {
		return err
	}
	b.WriteString("}\n")
	return nil
}

// emitRetryTail ends the attempt loop of a step: the success check, the failure actions, and the loop end.
func emitRetryTail(b *bytes.Buffer, st step, retry *action, success, failOut string) error {
	fmt.Fprintf(b, "if %s { break }\n", success)
	if err := emitFailure(b, st, retry, failOut); err != nil {
		return err
	}
	b.WriteString(failOut + "}\n")
	return nil
}

// emitSuccess writes the onSuccess actions and the code after the step.
func emitSuccess(b *bytes.Buffer, st step, after string, labels map[string]string) error {
	for _, a := range st.OnSuccess {
		if a.Type != actionEnd && a.Type != actionGoto {
			return fmt.Errorf("onSuccess type %q not supported", a.Type)
		}
		if err := rejectExtra("onSuccess "+a.Name, a.Extra); err != nil {
			return err
		}
		c, err := allOf(a.Criteria)
		if err != nil {
			return err
		}
		if a.Type == actionGoto {
			fmt.Fprintf(b, "if %s { goto %s }\n", c, labels[*a.StepID])
			continue
		}
		fmt.Fprintf(b, "if %s { return Outcome{Step: %q, Status: resp.Status, Body: resp.Body, Raw: resp.Raw, Success: true%s}, nil }\n", c, st.StepID, summaryField(st))
	}
	b.WriteString(after)
	return nil
}

// callFor returns the declarations and the statements that make the call of a step. They set resp and err.
func callFor(st step, inputs map[string]bool, ops map[string]operation, ctxName string) (decl, call string, err error) {
	if st.Hook != "" {
		return "", fmt.Sprintf("err = env.hook(ctx, %q)\nresp = Response{Status: 200}\n", st.Hook), nil
	}
	if st.WorkflowID != "" {
		args, err := subInputs(st, inputs)
		if err != nil {
			return "", "", err
		}
		call = fmt.Sprintf("sub, err = %s(%s, env, %s)\nresp = Response{Status: sub.Status, Body: sub.Body, Raw: sub.Raw}\n", goName(st.WorkflowID), ctxName, args)
		return "var sub Outcome\n", call, nil
	}
	req, err := requestLit(st, inputs, ops)
	if err != nil {
		return "", "", err
	}
	return "", fmt.Sprintf("resp, err = env.Call(%s, %s)\n", ctxName, req), nil
}

// emitFailure writes the onFailure actions. A retry action needs the loop that retry is set for.
func emitFailure(b *bytes.Buffer, st step, retry *action, failOut string) error {
	for _, a := range st.OnFailure {
		if err := rejectExtra("onFailure "+a.Name, a.Extra); err != nil {
			return err
		}
		c, err := allOf(a.Criteria)
		if err != nil {
			return err
		}
		fmt.Fprintf(b, "if %s {\n", c)
		switch a.Type {
		case actionEnd:
			b.WriteString(failOut)
		case "retry":
			if retry == nil {
				return errors.New("retry needs a loop")
			}
			errOut := fmt.Sprintf("return Outcome{Step: %q, Status: resp.Status, Body: resp.Body, Raw: resp.Raw%s}, err", st.StepID, messageFields(st))
			if retry.RetryTimeout != nil {
				fmt.Fprintf(b, "if budget.Err() != nil { %s}\n", failOut)
				fmt.Fprintf(b, "if err := env.Sleep(budget, seconds(%v)); err != nil {\nif budget.Err() != nil { %s}\n%s\n}\n", *a.RetryAfter, failOut, errOut)
			} else {
				fmt.Fprintf(b, "if limit >= 0 && attempt >= limit { %s}\n", failOut)
				fmt.Fprintf(b, "if err := env.Sleep(ctx, seconds(%v)); err != nil { %s }\n", *a.RetryAfter, errOut)
			}
			b.WriteString("continue\n")
		default:
			return fmt.Errorf("onFailure type %q not supported", a.Type)
		}
		b.WriteString("}\n")
	}
	return nil
}

// retryOf returns the one retry action of st, or nil. It checks that the retry has a limit or a budget.
func retryOf(st step) (*action, error) {
	var found *action
	for i := range st.OnFailure {
		a := &st.OnFailure[i]
		switch a.Type {
		case actionEnd:
		case "retry":
			if found != nil {
				return nil, errors.New("more than one retry action")
			}
			if err := rejectExtra("onFailure "+a.Name, a.Extra); err != nil {
				return nil, err
			}
			if a.RetryAfter == nil || !(*a.RetryAfter >= 0 && *a.RetryAfter <= maxRetryAfter) {
				return nil, errors.New("retry needs retryAfter from 0 to 9e9 seconds")
			}
			switch {
			case a.RetryTimeout != nil && a.RetryLimit != nil:
				return nil, errors.New("retry takes retryLimit or x-retryTimeout, not both")
			case a.RetryTimeout != nil:
				if !(*a.RetryTimeout > 0 && *a.RetryTimeout <= maxRetryAfter) {
					return nil, errors.New("x-retryTimeout must be above 0 and at most 9e9 seconds")
				}
			case a.RetryLimit != nil:
				if *a.RetryLimit < 0 {
					return nil, errors.New("retryLimit must not be negative")
				}
			default:
				return nil, errors.New("retry needs retryLimit or x-retryTimeout")
			}
			found = a
		default:
			return nil, fmt.Errorf("onFailure type %q not supported", a.Type)
		}
	}
	return found, nil
}

// subInputs returns the Go map that passes the parameters of a workflow step to the called workflow.
func subInputs(st step, inputs map[string]bool) (string, error) {
	if st.RequestBody != nil {
		return "", errors.New("requestBody is not supported on a workflow step")
	}
	parts := make([]string, 0, len(st.Parameters))
	for _, p := range st.Parameters {
		if err := rejectExtra("parameter "+p.Name, p.Extra); err != nil {
			return "", err
		}
		if p.In != "" {
			return "", fmt.Errorf("parameter %s: in %q is not supported on a workflow step", p.Name, p.In)
		}
		m := inputRe.FindStringSubmatch(p.Value)
		if m == nil {
			return "", fmt.Errorf("parameter %s: value %q, only $inputs.NAME is supported", p.Name, p.Value)
		}
		inputs[m[1]] = true
		parts = append(parts, fmt.Sprintf("%q: inputs[%q]", p.Name, m[1]))
	}
	return "map[string]any{" + strings.Join(parts, ", ") + "}", nil
}

// requestLit returns a Go literal of the Request for st.
func requestLit(st step, inputs map[string]bool, ops map[string]operation) (string, error) {
	op := ops[st.OperationID]
	replyJSON := (st.ReplyJSON != nil && *st.ReplyJSON) || (op.replyJSON && op.method == "GET")
	parts := []string{fmt.Sprintf("OperationID: %q", st.OperationID), fmt.Sprintf("Method: %q", op.method), fmt.Sprintf("Template: %q", op.template), fmt.Sprintf("ReplyJSON: %t", replyJSON)}
	var ps, qs []string
	for _, p := range st.Parameters {
		if err := rejectExtra("parameter "+p.Name, p.Extra); err != nil {
			return "", err
		}
		if p.In != inPath && p.In != "query" {
			return "", fmt.Errorf("parameter %s: in %q not supported", p.Name, p.In)
		}
		m := inputRe.FindStringSubmatch(p.Value)
		if m == nil {
			return "", fmt.Errorf("parameter %s: value %q, only $inputs.NAME is supported", p.Name, p.Value)
		}
		inputs[m[1]] = true
		if p.In == "query" {
			qs = append(qs, fmt.Sprintf("%q: inputs[%q]", p.Name, m[1]))
		} else {
			ps = append(ps, fmt.Sprintf("%q: inputs[%q]", p.Name, m[1]))
		}
	}
	if len(ps) > 0 {
		parts = append(parts, "Path: map[string]any{"+strings.Join(ps, ", ")+"}")
	}
	if len(qs) > 0 {
		parts = append(parts, "Query: map[string]any{"+strings.Join(qs, ", ")+"}")
	}
	if st.RequestBody != nil {
		if err := rejectExtra("requestBody", st.RequestBody.Extra); err != nil {
			return "", err
		}
		payload, err := literal(st.RequestBody.Payload, inputs)
		if err != nil {
			return "", err
		}
		if _, ok := st.RequestBody.Payload.(map[string]any); ok {
			payload = "omitNil(" + payload + ")"
		}
		parts = append(parts, fmt.Sprintf("ContentType: %q", st.RequestBody.ContentType), "Body: "+payload)
	}
	return "Request{" + strings.Join(parts, ", ") + "}", nil
}

// allOf returns a Go expression that is true when every criterion holds.
func allOf(cs []criterion) (string, error) {
	if len(cs) == 0 {
		return "true", nil
	}
	parts := make([]string, 0, len(cs))
	for _, c := range cs {
		e, err := condition(c)
		if err != nil {
			return "", err
		}
		parts = append(parts, e)
	}
	return strings.Join(parts, " && "), nil
}

func condition(c criterion) (string, error) {
	if err := rejectExtra("criterion "+c.Condition, c.Extra); err != nil {
		return "", err
	}
	if c.Context == "$statusCode" && c.Type == "regex" {
		if _, err := regexp.Compile(c.Condition); err != nil {
			return "", fmt.Errorf("criterion %q: %w", c.Condition, err)
		}
		return fmt.Sprintf("statusMatches(%q, resp.Status)", c.Condition), nil
	}
	if c.Context != "" || (c.Type != "" && c.Type != "simple") {
		return "", fmt.Errorf("criterion %q: context %q, type %q not supported", c.Condition, c.Context, c.Type)
	}
	if m := statusRe.FindStringSubmatch(c.Condition); m != nil {
		return "resp.Status == " + m[1], nil
	}
	if m := inputNullRe.FindStringSubmatch(c.Condition); m != nil {
		return fmt.Sprintf("inputs[%q] %s nil", m[1], m[2]), nil
	}
	if m := bodyRe.FindStringSubmatch(c.Condition); m != nil {
		if strings.Contains(m[1], "~") {
			return "", fmt.Errorf("criterion %q: JSON Pointer escapes are not supported", c.Condition)
		}
		if slices.ContainsFunc(strings.Split(m[1], "/")[1:], digitsRe.MatchString) {
			return "", fmt.Errorf("criterion %q: array indexes are not supported", c.Condition)
		}
		return fmt.Sprintf("bodyEquals(resp.Body, %q, %q)", m[1], m[2]), nil
	}
	return "", fmt.Errorf("criterion %q not supported", c.Condition)
}

// literal returns a Go literal for a value from the YAML payload. A string $inputs.NAME refers to an input.
func literal(v any, inputs map[string]bool) (string, error) {
	switch x := v.(type) {
	case nil:
		return "nil", nil
	case string:
		if m := inputRe.FindStringSubmatch(x); m != nil {
			inputs[m[1]] = true
			return fmt.Sprintf("inputs[%q]", m[1]), nil
		}
		if strings.HasPrefix(x, "$") {
			return "", fmt.Errorf("payload value %q: runtime expressions are not supported", x)
		}
		return strconv.Quote(x), nil
	case bool:
		return strconv.FormatBool(x), nil
	case int:
		return strconv.Itoa(x), nil
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			lv, err := literal(x[k], inputs)
			if err != nil {
				return "", err
			}
			if x[k] == nil {
				lv = "jsonNull{}"
			}
			parts = append(parts, fmt.Sprintf("%q: %s", k, lv))
		}
		return "map[string]any{" + strings.Join(parts, ", ") + "}", nil
	}
	return "", fmt.Errorf("payload value %v (%T) not supported", v, v)
}
