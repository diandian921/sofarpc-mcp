package tools

import (
	"encoding/json"
	"fmt"

	"github.com/diandian921/sofarpc-mcp/internal/app"
	"github.com/diandian921/sofarpc-mcp/internal/presentation"
)

var invokeDescription = fmt.Sprintf("Invoke a SofaRPC method over direct BOLT. Reuse the resolved server. Preview complex requests with sofarpc_invoke_plan first. "+
	"Prefer named arguments from sofarpc_describe or use paramTypes + orderedArguments for known exact signatures. "+
	"Local @SofaService declarations and JSON admission determine JSON vs Hessian2. See meta.serialization for format, source and warnings. "+
	"ok=true does not establish business success. Judge data.result by the method contract. ASSERTION_FAILED still carries a response. "+
	"resultPath can hide status fields. Arrays longer than %d items get a $truncated marker. "+
	"If error.details.executionState is unknown or sending is uncertain, check business records and do not resend automatically.", presentation.MaxArrayItems)

// InvokeArgs are the arguments shared by sofarpc_invoke and sofarpc_invoke_plan.
// Only the schema-advertised names are accepted: the undocumented types/args aliases
// were removed so the input schema and the handler agree (decodeStrict rejects any
// other key as an unknown field).
type InvokeArgs struct {
	Server           string                   `json:"server,omitempty"`
	Project          string                   `json:"project,omitempty"`
	Profile          string                   `json:"profile,omitempty"`
	Service          string                   `json:"service"`
	Method           string                   `json:"method"`
	ParamTypes       []string                 `json:"paramTypes,omitempty"`
	OrderedArguments []interface{}            `json:"orderedArguments,omitempty"`
	Arguments        map[string]interface{}   `json:"arguments,omitempty"`
	Attachments      map[string]string        `json:"attachments,omitempty"`
	TimeoutMS        int                      `json:"timeoutMs,omitempty"`
	RawResult        bool                     `json:"rawResult,omitempty"`
	Assertions       []presentation.Assertion `json:"assertions,omitempty"`
	ResultPath       string                   `json:"resultPath,omitempty"`
}

// validate rejects argument combinations the schema documents as mutually
// exclusive. The schema's "not" clause is documentation only (raw AddTool does
// not validate inputs), so the handler enforces it with a pinned recovery.
func (a InvokeArgs) validate() (app.Result, bool) {
	if a.Arguments != nil && a.OrderedArguments != nil {
		return app.RenderFailureAdvised(app.CodeBadRequest,
			"provide either arguments or orderedArguments, not both", nil,
			"", "Pass named arguments (parameter names from sofarpc_describe) or paramTypes + orderedArguments — exactly one form."), false
	}
	return app.Result{}, true
}

func (a InvokeArgs) toInput() app.InvocationInput {
	input := app.InvocationInput{
		Project:     a.Project,
		Profile:     a.Profile,
		Server:      a.Server,
		Service:     a.Service,
		Method:      a.Method,
		ParamTypes:  a.ParamTypes,
		Attachments: a.Attachments,
		TimeoutMS:   a.TimeoutMS,
		RawResult:   a.RawResult,
		Assertions:  a.Assertions,
		ResultPath:  a.ResultPath,
	}
	if a.OrderedArguments != nil {
		input.OrderedArguments = a.OrderedArguments
		input.HasOrderedArguments = true
		return input
	}
	if a.Arguments != nil {
		input.NamedArguments = a.Arguments
	}
	return input
}

var invokeInputSchema = json.RawMessage(`{
  "type": "object",
  "additionalProperties": false,
  "required": ["service", "method"],
  "not": {"required": ["arguments", "orderedArguments"]},
  "properties": {
    "server": {"type": "string", "description": "Use data.server from sofarpc_resolve for both preview and invocation."},
    "project": {"type": "string", "description": "Project alone uses its activeProfile when configured."},
    "profile": {"type": "string", "description": "Optional project profile name. Requires project when server is omitted."},
    "service": {"type": "string", "description": "Service interface FQN."},
    "method": {"type": "string", "description": "Method name."},
    "paramTypes": {"type": "array", "items": {"type": "string"}, "description": "Optional Java parameter type FQNs for overload disambiguation."},
    "orderedArguments": {"type": "array", "description": "Arguments in method parameter order. Requires paramTypes when the source schema is unavailable. Mutually exclusive with arguments."},
    "arguments": {"type": "object", "additionalProperties": true, "description": "Named arguments keyed by Java parameter name (from sofarpc_describe), or a single DTO object when the method has one parameter. Preferred form; mutually exclusive with orderedArguments."},
    "attachments": {"type": "object", "additionalProperties": {"type": "string"}, "description": "Optional per-call SofaRPC request baggage. Merged with configured server/profile attachments; per-call values override configured defaults."},
    "timeoutMs": {"type": "integer", "minimum": 1, "description": "Optional total timeout in milliseconds."},
    "rawResult": {"type": "boolean", "description": "When true, include the decoded Java object shape alongside the flattened result."},
    "assertions": {
      "type": "array",
      "description": "Optional response checks. Each runs a $.path lookup on the flattened result; any failure makes the call isError while still returning data.result and data.assertions.",
      "items": {
        "type": "object",
        "additionalProperties": false,
        "required": ["path"],
        "properties": {
          "path": {"type": "string", "description": "JSONPath-lite into the flattened result, e.g. $.status or $.user.name."},
          "equals": {"description": "Expected value at path (any JSON type)."},
          "exists": {"type": "boolean", "description": "Assert the path exists (true) or is absent (false); use instead of equals."}
        }
      }
    },
    "resultPath": {"type": "string", "description": "Optional $.path; when set, data.result is narrowed to just that subtree (rawResult still returns the full tree)."}
  }
}`)

var invokePlanInputSchema = append(json.RawMessage(nil), invokeInputSchema...)
