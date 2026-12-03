package app

import (
	"context"
	"fmt"
	"time"

	"github.com/diandian921/sofarpc-mcp/internal/appconfig"
	"github.com/diandian921/sofarpc-mcp/internal/direct"
	"github.com/diandian921/sofarpc-mcp/internal/javavalue"
	"github.com/diandian921/sofarpc-mcp/internal/presentation"
	"github.com/diandian921/sofarpc-mcp/internal/schema"
)

func (s *Service) PlanInvocation(ctx context.Context, input InvocationInput) (InvocationPlan, error) {
	if err := ctx.Err(); err != nil {
		return InvocationPlan{}, err
	}
	start := time.Now()
	if input.Service == "" {
		return InvocationPlan{}, &DomainError{Kind: ErrServiceNotFound, Message: "service is required"}
	}
	if input.Method == "" {
		return InvocationPlan{}, &DomainError{Kind: ErrMethodNotFound, Message: "method is required"}
	}
	if input.Address != "" {
		return s.planExplicitAddressInvocation(input, start)
	}
	cfg, err := s.loadConfig()
	if err != nil {
		return InvocationPlan{}, err
	}
	serverSelection, err := SelectServer(cfg, ServerSelector{
		Project: input.Project, Profile: input.Profile, Server: input.Server, Required: true,
	})
	if err != nil {
		return InvocationPlan{}, err
	}
	if !serverSelection.Found {
		return InvocationPlan{}, fmt.Errorf("server is required")
	}
	projectSelection, err := SelectProject(cfg, ProjectSelector{
		Project: input.Project,
		Server:  serverSelection.Name,
	})
	if err != nil {
		return InvocationPlan{}, err
	}
	src := s.newPlanIndex(ctx, projectSelection.Name, projectSelection.Project)
	args, paramTypes, warnings, rawArgs, err := s.planArguments(src, input.Service, input.Method, input)
	if err != nil {
		return InvocationPlan{}, err
	}
	serialization, err := s.selectSerialization(ctx, src, input.Service, input.Method, paramTypes)
	if err != nil {
		return InvocationPlan{}, err
	}
	warnings = append(warnings, serialization.Warnings...)
	var jsonArgs []interface{}
	if serialization.IsJSON() {
		jsonArgs = rawArgs
	}
	timeoutMS := input.TimeoutMS
	if timeoutMS <= 0 {
		timeoutMS = serverSelection.Server.TimeoutMS
	}
	endpoint := endpointFromServer(serverSelection.Name, serverSelection.Server, timeoutMS)
	endpoint.Attachments = mergeStringMaps(endpoint.Attachments, input.Attachments)
	return InvocationPlan{
		Project:       ProjectRef{Name: projectSelection.Name, Info: projectSelection.Project},
		Profile:       serverSelection.Server.Profile,
		Server:        serverSelection.Name,
		Endpoint:      endpoint,
		Service:       input.Service,
		Method:        MethodSignature{Name: input.Method, ParamTypes: paramTypes},
		Arguments:     args,
		JSONArguments: jsonArgs,
		Serialization: serialization,
		Timeout:       time.Duration(timeoutMS) * time.Millisecond,
		TimeoutMS:     timeoutMS,
		RawResult:     input.RawResult,
		Assertions:    input.Assertions,
		ResultPath:    input.ResultPath,
		Warnings:      warnings,
		Diagnostics: Diagnostics{
			Timing: map[string]int64{
				"planMs": time.Since(start).Milliseconds(),
			},
			Resolution: map[string]interface{}{
				"project":        projectSelection.Name,
				"profile":        serverSelection.Server.Profile,
				"server":         serverSelection.Name,
				"service":        input.Service,
				"method":         input.Method,
				"endpointSource": "configured-server",
			},
			Warnings: warnings,
		},
	}, nil
}

func (s *Service) planExplicitAddressInvocation(input InvocationInput, start time.Time) (InvocationPlan, error) {
	if !input.HasOrderedArguments {
		return InvocationPlan{}, &DomainError{Kind: ErrArgumentTypeMismatch, Message: "orderedArguments are required when address is explicit"}
	}
	if len(input.ParamTypes) == 0 {
		return InvocationPlan{}, &DomainError{Kind: ErrArgumentTypeMismatch, Message: "paramTypes are required when address is explicit"}
	}
	if len(input.ParamTypes) != len(input.OrderedArguments) {
		return InvocationPlan{}, &DomainError{Kind: ErrArgumentTypeMismatch, Message: fmt.Sprintf("paramTypes length (%d) does not match orderedArguments length (%d)", len(input.ParamTypes), len(input.OrderedArguments)), Details: map[string]interface{}{"paramTypeCount": len(input.ParamTypes), "argumentCount": len(input.OrderedArguments)}}
	}
	timeoutMS := input.TimeoutMS
	if timeoutMS <= 0 {
		timeoutMS = appconfig.DefaultServerTimeoutMS
	}
	protocol := input.Protocol
	if protocol == "" {
		protocol = appconfig.DefaultServerProtocol
	}
	appName := input.AppName
	if appName == "" {
		appName = appconfig.DefaultServerAppName
	}
	endpoint := Endpoint{
		Address:     input.Address,
		Protocol:    protocol,
		TimeoutMS:   timeoutMS,
		AppName:     appName,
		Attachments: copyStringMap(input.Attachments),
	}
	warnings := []PlanWarning(nil)
	if needsSchemaAnnotation(input.ParamTypes) {
		warnings = append(warnings, PlanWarning{
			Code:    "SCHEMA_ANNOTATION_SKIPPED",
			Message: "explicit address invocation has no configured project schema; DTO fields are encoded without field type metadata",
		})
	}
	args := untypedArguments(input.OrderedArguments, input.ParamTypes)
	if err := validateSpecialArgs(args); err != nil {
		return InvocationPlan{}, err
	}
	return InvocationPlan{
		Endpoint:      endpoint,
		Service:       input.Service,
		Method:        MethodSignature{Name: input.Method, ParamTypes: append([]string(nil), input.ParamTypes...)},
		Arguments:     args,
		Serialization: defaultSerialization(),
		Timeout:       time.Duration(timeoutMS) * time.Millisecond,
		TimeoutMS:     timeoutMS,
		RawResult:     input.RawResult,
		Assertions:    input.Assertions,
		ResultPath:    input.ResultPath,
		Warnings:      warnings,
		Diagnostics: Diagnostics{
			Timing: map[string]int64{"planMs": time.Since(start).Milliseconds()},
			Resolution: map[string]interface{}{
				"service":        input.Service,
				"method":         input.Method,
				"endpointSource": "explicit-address",
			},
			Warnings: warnings,
		},
	}, nil
}

func (s *Service) ExecuteInvocation(ctx context.Context, plan InvocationPlan) InvocationExecution {
	out, err := direct.Invoke(ctx, directRequestFromPlan(plan))
	if err != nil {
		details := map[string]interface{}{
			"address":      plan.Endpoint.Address,
			"service":      plan.Service,
			"method":       plan.Method.Name,
			"rpcTimeoutMs": plan.TimeoutMS,
		}
		if len(out.Diagnostics) > 0 {
			details["transport"] = out.Diagnostics
		}
		addExecutionState(details, out)
		return InvocationExecution{
			OK:   false,
			Code: errorCode(err),
			Error: &ExecutionError{
				Message: err.Error(),
				Details: details,
			},
			Meta: map[string]interface{}{"runtime": "go", "serialization": serializationMeta(plan, out)},
		}
	}
	// A JSON response is already the business value tree; the Hessian object
	// flattening would rewrite business keys such as fields, entries and items.
	result := out.AppResponse
	if !plan.Serialization.IsJSON() {
		result = presentation.Flatten(out.AppResponse)
	}
	data, failCount := buildInvokeData(result, out.AppResponse, plan.RawResult, out.Elapsed.Milliseconds(), out.Diagnostics, plan.Assertions, plan.ResultPath)
	meta := map[string]interface{}{"runtime": "go", "transport": "direct-bolt", "serialization": serializationMeta(plan, out)}
	if failCount > 0 {
		return InvocationExecution{
			OK:   false,
			Code: CodeAssertionFailed,
			Data: data,
			Error: &ExecutionError{
				Message: fmt.Sprintf("%d of %d assertions failed", failCount, len(plan.Assertions)),
				Details: map[string]interface{}{"service": plan.Service, "method": plan.Method.Name},
			},
			Meta: meta,
		}
	}
	return InvocationExecution{
		OK:   true,
		Code: CodeSuccess,
		Data: data,
		Meta: meta,
	}
}

// Execution states reported on a failed invocation.
const (
	ExecutionStateNotSent = "notSent"
	ExecutionStateUnknown = "unknown"
)

// addExecutionState records whether the request can have reached the server.
// Only a failure before the first write proves it was not sent; any later
// failure leaves the business execution unknown and the call unsafe to resend.
func addExecutionState(details map[string]interface{}, out direct.Outcome) {
	if !out.WriteAttempted {
		details["executionState"] = ExecutionStateNotSent
		details["retrySafe"] = true
	} else {
		details["executionState"] = ExecutionStateUnknown
		details["retrySafe"] = false
	}
	if out.RequestID != 0 {
		details["boltRequestId"] = boltRequestIDForms(out.RequestID)
	}
}

// boltRequestIDForms renders a BOLT request id as Go reads it (unsigned), as
// Java logs it (signed int) and as hex, since the high bit makes the two differ.
func boltRequestIDForms(id uint32) map[string]interface{} {
	return map[string]interface{}{
		"unsigned": id,
		"signed":   int32(id),
		"hex":      fmt.Sprintf("0x%08x", id),
	}
}

func serializationMeta(plan InvocationPlan, out direct.Outcome) map[string]interface{} {
	meta := map[string]interface{}{
		"serializeType":       plan.Serialization.Format,
		"serializeTypeSource": plan.Serialization.Source,
		"sent":                out.WriteAttempted,
	}
	if len(plan.Serialization.Warnings) > 0 {
		meta["warnings"] = plan.Serialization.Warnings
	}
	if out.ResponseCodec != 0 {
		meta["responseCodec"] = out.ResponseCodec
	}
	if out.TraceID != "" {
		meta["traceId"] = out.TraceID
	}
	return meta
}

// buildInvokeData assembles a successful invocation's data envelope: the flattened
// result (optionally narrowed to a resultPath subtree), the optional rawResult tree,
// any assertion outcomes, plus timing. It returns the failed-assertion count so the
// caller can flip OK=false while still emitting data.result/data.assertions (the
// contract RenderExecution documents). Assertions and resultPath both evaluate on
// the full tree; only afterwards is the displayed result truncated for size.
// Transport diagnostics are emitted only when they can matter — on failed
// assertions or an explicit rawResult — not as per-call noise.
func buildInvokeData(flattened, raw interface{}, rawResult bool, elapsedMs int64, diagnostics interface{}, assertions []presentation.Assertion, resultPath string) (map[string]interface{}, int) {
	data := map[string]interface{}{
		"result":    flattened,
		"elapsedMs": elapsedMs,
	}
	failCount := 0
	if len(assertions) > 0 {
		outcomes, failed := presentation.EvaluateAssertions(flattened, assertions)
		data["assertions"] = outcomes
		failCount = failed
	}
	if resultPath != "" {
		sub, matched := presentation.LookupPath(flattened, resultPath)
		if matched {
			data["result"] = sub
		} else {
			data["result"] = nil
		}
		data["resultPathMatched"] = matched
	}
	if truncated, cut := presentation.TruncateArrays(data["result"], presentation.MaxArrayItems); cut {
		data["result"] = truncated
		data["resultTruncated"] = true
	}
	if rawResult {
		// rawResult stays untruncated but must be JSON-safe: Hessian references can
		// produce cycles that encoding/json cannot marshal.
		data["rawResult"] = presentation.JSONSafe(raw)
	}
	if diagnostics != nil && (rawResult || failCount > 0) {
		data["diagnostics"] = diagnostics
	}
	return data, failCount
}

func directRequestFromPlan(plan InvocationPlan) direct.Request {
	return direct.Request{
		Address:       plan.Endpoint.Address,
		Service:       plan.Service,
		Method:        plan.Method.Name,
		ArgTypes:      plan.Method.ParamTypes,
		Args:          plan.DirectArgs(),
		JSONArgs:      plan.JSONArguments,
		Serialization: directSerialization(plan.Serialization),
		Timeout:       plan.Timeout,
		AppName:       plan.Endpoint.AppName,
		Attachments:   copyStringMap(plan.Endpoint.Attachments),
	}
}

func copyStringMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func mergeStringMaps(base, override map[string]string) map[string]string {
	out := copyStringMap(base)
	if len(override) == 0 {
		return out
	}
	if out == nil {
		out = make(map[string]string, len(override))
	}
	for k, v := range override {
		out[k] = v
	}
	return out
}

// planArguments returns the typed Hessian arguments, their wire types, plan
// warnings, and the caller's plain JSON values in the same signature order.
func (s *Service) planArguments(src *planIndex, service, method string, input InvocationInput) ([]javavalue.TypedValue, []string, []PlanWarning, []interface{}, error) {
	if input.HasOrderedArguments {
		args, types, warnings, err := s.planOrderedArguments(src, service, method, input)
		if err != nil {
			return nil, nil, warnings, nil, err
		}
		return args, types, warnings, append([]interface{}(nil), input.OrderedArguments...), nil
	}
	if input.NamedArguments == nil {
		return nil, nil, nil, nil, &DomainError{Kind: ErrArgumentTypeMismatch, Message: "either orderedArguments or arguments is required"}
	}
	methodSchema, desc, err := s.resolveMethodDescription(src, service, method, input.ParamTypes)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	if len(methodSchema.Parameters) == 1 {
		param := methodSchema.Parameters[0]
		if _, ok := input.NamedArguments[param.Name]; !ok && acceptsWholeDTO(param.Type, methodSchema, desc.Types) {
			typed := []javavalue.TypedValue{typedValueForParam(input.NamedArguments, param.Type, methodSchema, desc)}
			if err := validateSpecialArgs(typed); err != nil {
				return nil, nil, nil, nil, err
			}
			return typed, []string{rpcParamTypeForMethod(param.Type, methodSchema)}, nil, []interface{}{input.NamedArguments}, nil
		}
	}
	ordered := make([]javavalue.TypedValue, 0, len(methodSchema.Parameters))
	resolvedTypes := make([]string, 0, len(methodSchema.Parameters))
	raw := make([]interface{}, 0, len(methodSchema.Parameters))
	for _, param := range methodSchema.Parameters {
		value, ok := input.NamedArguments[param.Name]
		if !ok {
			return nil, nil, nil, nil, &DomainError{Kind: ErrArgumentTypeMismatch, Message: fmt.Sprintf("missing argument %q", param.Name), Details: map[string]interface{}{"parameter": param.Name}}
		}
		ordered = append(ordered, typedValueForParam(value, param.Type, methodSchema, desc))
		resolvedTypes = append(resolvedTypes, rpcParamTypeForMethod(param.Type, methodSchema))
		raw = append(raw, value)
	}
	if err := validateSpecialArgs(ordered); err != nil {
		return nil, nil, nil, nil, err
	}
	return ordered, resolvedTypes, nil, raw, nil
}

func (s *Service) planOrderedArguments(src *planIndex, service, method string, input InvocationInput) ([]javavalue.TypedValue, []string, []PlanWarning, error) {
	paramTypes := append([]string(nil), input.ParamTypes...)
	var warnings []PlanWarning
	var methodSchema schema.Method
	var desc schema.Description
	hasSchema := false
	if len(paramTypes) == 0 {
		resolved, resolvedDesc, err := s.resolveMethodDescription(src, service, method, nil)
		if err != nil {
			return nil, nil, nil, err
		}
		if len(resolved.Parameters) != len(input.OrderedArguments) {
			return nil, nil, nil, &DomainError{Kind: ErrArgumentTypeMismatch, Message: fmt.Sprintf("resolved method has %d parameters, got %d arguments", len(resolved.Parameters), len(input.OrderedArguments)), Details: map[string]interface{}{"expected": len(resolved.Parameters), "actual": len(input.OrderedArguments)}}
		}
		methodSchema = resolved
		desc = resolvedDesc
		hasSchema = true
		paramTypes = rpcParamTypesForMethod(methodSchema)
	} else if needsSchemaAnnotation(paramTypes) {
		if resolved, resolvedDesc, err := s.resolveMethodDescription(src, service, method, paramTypes); err == nil {
			methodSchema = resolved
			desc = resolvedDesc
			hasSchema = true
			paramTypes = rpcParamTypesForMethod(methodSchema)
		} else {
			warnings = append(warnings, PlanWarning{
				Code:    "SCHEMA_ANNOTATION_SKIPPED",
				Message: err.Error(),
			})
		}
	}
	if len(paramTypes) != len(input.OrderedArguments) {
		return nil, nil, warnings, &DomainError{Kind: ErrArgumentTypeMismatch, Message: fmt.Sprintf("paramTypes length (%d) does not match orderedArguments length (%d)", len(paramTypes), len(input.OrderedArguments)), Details: map[string]interface{}{"paramTypeCount": len(paramTypes), "argumentCount": len(input.OrderedArguments)}}
	}
	if hasSchema && len(methodSchema.Parameters) == len(input.OrderedArguments) {
		args := typedArgumentsForMethod(input.OrderedArguments, methodSchema, desc)
		if err := validateSpecialArgs(args); err != nil {
			return nil, nil, warnings, err
		}
		return args, paramTypes, warnings, nil
	}
	untyped := untypedArguments(input.OrderedArguments, paramTypes)
	if err := validateSpecialArgs(untyped); err != nil {
		return nil, nil, warnings, err
	}
	return untyped, paramTypes, warnings, nil
}

func acceptsWholeDTO(paramType string, method schema.Method, types map[string]schema.TypeSchema) bool {
	resolved := javavalue.BaseJavaType(rpcValueTypeForMethod(paramType, method, types))
	typ, ok := types[resolved]
	return ok && typ.Kind == "class"
}

// planIndex loads a project's source index at most once while one call is
// planned, so argument preparation and serialization selection share one load.
type planIndex struct {
	load   func() (*schema.Index, error)
	idx    *schema.Index
	err    error
	loaded bool
}

func (s *Service) newPlanIndex(ctx context.Context, projectName string, project appconfig.Project) *planIndex {
	return &planIndex{load: func() (*schema.Index, error) { return s.LoadSourceIndex(ctx, projectName, project) }}
}

func (p *planIndex) get() (*schema.Index, error) {
	if !p.loaded {
		p.idx, p.err = p.load()
		p.loaded = true
	}
	return p.idx, p.err
}

func (s *Service) resolveMethodDescription(src *planIndex, service, method string, paramTypes []string) (schema.Method, schema.Description, error) {
	idx, err := src.get()
	if err != nil {
		return schema.Method{}, schema.Description{}, err
	}
	desc, err := schema.Describe(idx, service, method)
	if err != nil {
		return schema.Method{}, schema.Description{}, err
	}
	var matches []schema.Method
	for _, candidate := range desc.Methods {
		if len(paramTypes) > 0 && !sameParamTypes(candidate, paramTypes) {
			continue
		}
		matches = append(matches, candidate)
	}
	if len(matches) == 0 {
		return schema.Method{}, schema.Description{}, &DomainError{Kind: ErrMethodNotFound, Message: fmt.Sprintf("method %s.%s not found for supplied paramTypes", service, method), Details: map[string]interface{}{"service": service, "method": method, "paramTypes": paramTypes}}
	}
	if len(matches) > 1 {
		return schema.Method{}, schema.Description{}, &DomainError{Kind: ErrMethodAmbiguous, Message: fmt.Sprintf("method %s.%s is overloaded; provide paramTypes. Candidates: %s", service, method, methodSignatures(matches)), Details: map[string]interface{}{"service": service, "method": method, "candidates": methodSignatures(matches)}}
	}
	return matches[0], desc, nil
}
