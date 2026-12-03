package tools

import (
	"context"
	"encoding/json"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const compatibilityResourceURI = "sofarpc://compatibility"

// compatEntry is one row of the Java/Hessian type support summary.
type compatEntry struct {
	Feature string `json:"feature"`
	Status  string `json:"status"`
	Notes   string `json:"notes"`
}

// compatibilitySummary is a curated, machine-readable digest of the pure-Go
// BOLT type support (Hessian2 and JSON), kept as the machine-readable source of truth.
// It is safe to expose as a resource: no config, no secrets, just the runtime's
// Java/Hessian capability matrix. Built from structs so it is always valid JSON.
var compatibilitySummary = func() json.RawMessage {
	doc := map[string]interface{}{
		"runtime":   "pure Go direct BOLT; Hessian2 by default, JSON when the local @SofaService declaration says json",
		"reference": "README.md#runtime-boundaries",
		"types": []compatEntry{
			{"Integer / Long / Double", "supported", "Numeric request encoding uses the declared Java types, so values do not depend on Go JSON number shape."},
			{"String", "supported", "UTF-16 length with Java-compatible CESU-8 bytes; non-BMP characters supported."},
			{"BigDecimal", "supported", "Flattened result is a JSON number."},
			{"BigInteger", "supported", "Encoded as the signum/mag object form; request input is a string or integer JSON number."},
			{"byte[]", "supported", "Request input is an array of bytes in [-128, 255]; response JSON uses base64."},
			{"DTO object / nested DTO", "supported", "Shared object references are not preserved on request encoding."},
			{"List / Set", "supported", "Set is serialized by Java as a typed list and decodes to an ordered list shape."},
			{"Map", "partial", "Hessian2 decoding converts map keys to strings, so both result and rawResult use string keys. Distinct keys with the same string representation can overwrite each other."},
			{"java.time.LocalDate / LocalDateTime / Instant", "supported", "Request arguments accept ISO 8601 strings."},
			{"java.time.LocalTime", "supported", "Request arguments accept ISO 8601 local times such as 10:30 or 10:30:15.123."},
			{"java.util.Date", "supported", "Request input is epoch millis as a number; Date strings are rejected during invoke_plan."},
			{"Enum", "partial", "Needs source schema to encode as a Java enum object; explicit-address calls without schema cannot infer enum types."},
			{"Overloaded methods", "supported", "Provide paramTypes when overloads are ambiguous."},
			{"Cyclic request values", "rejected", "Object reference / cycle preservation is not implemented for request encoding."},
			{"Cyclic / shared object responses", "supported", "Hessian back-references resolve into shared objects; presentation cuts cycles with a $circularRef marker."},
			{"JSON services (serializeType=json)", "partial", "Chosen per call from the local @SofaService declaration. A method is sent as JSON only when it is the only method of that name on the interface and its parents, does not return void, and every argument type binds without guessing (no Object, Serializable, raw collections, wildcards, type variables, abstract DTOs, DTOs whose parents lack source, or Jackson binding annotations); otherwise Hessian2 is sent with a warning. Results are the plain JSON tree, numbers keep full precision, and a remote error keeps only the message."},
		},
		"notes": []string{
			"Schema-known param/DTO types drive numeric and enum encoding.",
			"Set rawResult=true on sofarpc_invoke to inspect the decoded Java object tree.",
			"For JSON calls the target Jackson mapper coerces mismatched scalars by default and rounds decimals beyond about 15 significant digits (send such BigDecimal values as strings); check plan.jsonBody before invoking.",
		},
	}
	body, err := json.Marshal(doc)
	if err != nil {
		panic(err)
	}
	return body
}()

// AddCompatibilityResource registers the read-only sofarpc://compatibility resource and
// turns on the server's resources capability. The config file is intentionally NOT
// exposed as a resource because it can carry credential-bearing attachments.
func AddCompatibilityResource(srv *mcpsdk.Server) {
	srv.AddResource(&mcpsdk.Resource{
		Name:        "compatibility",
		Title:       "SofaRPC Type Compatibility",
		URI:         compatibilityResourceURI,
		Description: "Read-only Java type support matrix (Hessian2 and JSON) for the pure-Go BOLT runtime. No config or secrets.",
		MIMEType:    "application/json",
	}, func(_ context.Context, _ *mcpsdk.ReadResourceRequest) (*mcpsdk.ReadResourceResult, error) {
		return &mcpsdk.ReadResourceResult{
			Contents: []*mcpsdk.ResourceContents{
				{URI: compatibilityResourceURI, MIMEType: "application/json", Text: string(compatibilitySummary)},
			},
		}, nil
	})
}
