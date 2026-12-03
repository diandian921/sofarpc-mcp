package tools

import (
	"encoding/json"
	"fmt"

	"github.com/diandian921/sofarpc-mcp/internal/app"
	"github.com/diandian921/sofarpc-mcp/internal/presentation"
)

var invokeDescription = fmt.Sprintf("Invoke a SofaRPC method over direct BOLT. The wire format follows the service's local @SofaService declaration: JSON when it declares serializeType=json and the method passes JSON admission, Hessian2 otherwise; meta.serialization reports the format, its source and any warning. If error.details.executionState is \"unknown\", the request may already have run on the server: do not resend it automatically. Prefer named arguments (parameter names from sofarpc_describe); use paramTypes + orderedArguments only when the source schema is unavailable or the method is overloaded — never both forms. For complex payloads run sofarpc_invoke_plan first with the same arguments. To keep large results small, pass resultPath ($.path subtree) and assertions instead of reading the whole result; arrays longer than %d items are truncated with a $truncated marker. Note: ok=true means the RPC completed — business success lives inside data.result (e.g. success/errorMsg fields).", presentation.MaxArrayItems)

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
			"", "Pass named arguments (parameter names from sofarpc_describe) or paramTypes + orderedArguments — exactly one form — then retry."), false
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
    "server": {"type": "string", "description": "Configured server name. Optional only when exactly one matching server can be inferred."},
    "project": {"type": "string", "description": "Optional project name used to infer a single bound server."},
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
