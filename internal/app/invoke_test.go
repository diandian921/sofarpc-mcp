package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/diandian921/sofarpc-mcp/internal/appconfig"
	"github.com/diandian921/sofarpc-mcp/internal/javavalue"
	"github.com/diandian921/sofarpc-mcp/internal/schema"
)

type fakeStore struct {
	cfg appconfig.Config
}

func (s fakeStore) Load() (appconfig.Config, error) {
	return s.cfg, nil
}

type fakeSource struct {
	idx *schema.Index
}

func (s fakeSource) Load(ctx context.Context, projectName string, project appconfig.Project) (*schema.Index, error) {
	return s.idx, nil
}

func fakeSourceFor(desc schema.Description) fakeSource {
	return fakeSource{idx: &schema.Index{
		Methods:  desc.Methods,
		Types:    desc.Types,
		Warnings: desc.Warnings,
	}}
}

func TestRPCParamTypeForMethodExpandsImportedDTO(t *testing.T) {
	method := schema.Method{
		Package: "com.example.facade",
		Imports: map[string]string{
			"UserRequest": "com.example.model.UserRequest",
		},
		Parameters: []schema.Parameter{{Name: "request", Type: "UserRequest"}},
	}

	if got := rpcParamTypeForMethod("UserRequest", method); got != "com.example.model.UserRequest" {
		t.Fatalf("rpcParamTypeForMethod imported DTO = %q", got)
	}
	if got := rpcParamTypeForMethod("SamePackageRequest", method); got != "com.example.facade.SamePackageRequest" {
		t.Fatalf("rpcParamTypeForMethod same package DTO = %q", got)
	}
	if got := rpcParamTypeForMethod("Long", method); got != "java.lang.Long" {
		t.Fatalf("rpcParamTypeForMethod Long = %q", got)
	}
	if !sameParamTypes(method, []string{"com.example.model.UserRequest"}) {
		t.Fatalf("sameParamTypes should match FQN parameter")
	}
}

func TestMethodSignaturesIncludesOverloadCandidates(t *testing.T) {
	methods := []schema.Method{
		{
			Package:    "com.example",
			Method:     "query",
			Parameters: []schema.Parameter{{Name: "id", Type: "String"}},
		},
		{
			Package:    "com.example",
			Method:     "query",
			Parameters: []schema.Parameter{{Name: "request", Type: "QueryRequest"}},
		},
	}
	got := methodSignatures(methods)
	if !strings.Contains(got, "query(java.lang.String id)") || !strings.Contains(got, "query(com.example.QueryRequest request)") {
		t.Fatalf("signatures = %q", got)
	}
}

func TestTypedValueForParamAddsDTOFieldTypesWithoutMagicKeys(t *testing.T) {
	method := schema.Method{
		Package: "com.example.api",
		Imports: map[string]string{
			"UserRequest": "com.example.model.UserRequest",
		},
		Parameters: []schema.Parameter{{Name: "request", Type: "UserRequest"}},
	}
	desc := schema.Description{Types: map[string]schema.TypeSchema{
		"com.example.model.UserRequest": {
			Type: "com.example.model.UserRequest",
			Kind: "class",
			Fields: []schema.Field{
				{Name: "id", Type: "Long"},
				{Name: "ratio", Type: "Double"},
			},
		},
	}}
	typed := typedValueForParam(map[string]interface{}{"id": json.Number("5"), "ratio": json.Number("2.0")}, "UserRequest", method, desc)
	if typed.Kind != javavalue.KindObject || typed.JavaType != "com.example.model.UserRequest" {
		t.Fatalf("typed value = %#v", typed)
	}
	if typed.Fields["id"].JavaType != "java.lang.Long" || typed.Fields["ratio"].JavaType != "java.lang.Double" {
		t.Fatalf("fields = %#v", typed.Fields)
	}
	if _, exists := typed.Fields["__fieldTypes"]; exists {
		t.Fatalf("__fieldTypes should not be represented as a user field: %#v", typed.Fields)
	}
}

func TestTypedValueForJavaTypeKeepsByteArrayScalar(t *testing.T) {
	typed := typedValueForJavaType([]interface{}{json.Number("1"), json.Number("2"), json.Number("255")}, "byte[]", nil, 0)
	if typed.Kind != javavalue.KindScalar || typed.JavaType != "byte[]" {
		t.Fatalf("typed value = %#v", typed)
	}
}

func TestTypedValueForJavaTypeEncodesEnumAsJavaObject(t *testing.T) {
	types := map[string]schema.TypeSchema{
		"com.example.Status": {
			Type:       "com.example.Status",
			Kind:       "enum",
			EnumValues: []string{"ACTIVE", "INACTIVE"},
		},
	}
	typed := typedValueForJavaType("ACTIVE", "com.example.Status", types, 0)
	if typed.Kind != javavalue.KindObject || typed.JavaType != "com.example.Status" {
		t.Fatalf("typed enum = %#v", typed)
	}
	name := typed.Fields["name"]
	if name.Kind != javavalue.KindScalar || name.JavaType != "java.lang.String" || name.Scalar != "ACTIVE" {
		t.Fatalf("typed enum name = %#v", name)
	}

	wrapped := typedValueForJavaType(map[string]interface{}{"name": "INACTIVE"}, "com.example.Status", types, 0)
	if wrapped.Fields["name"].Scalar != "INACTIVE" {
		t.Fatalf("wrapped enum name = %#v", wrapped.Fields["name"])
	}

	nullEnum := typedValueForJavaType(nil, "com.example.Status", types, 0)
	if nullEnum.Kind != javavalue.KindScalar || nullEnum.JavaType != "com.example.Status" || nullEnum.Scalar != nil {
		t.Fatalf("null enum = %#v", nullEnum)
	}
}

func TestPlanNamedArgumentsUsesSourceIndexPort(t *testing.T) {
	cfg := appconfig.Config{
		Projects: map[string]appconfig.Project{
			"user": {WorkspaceRoot: "/unused"},
		},
		Servers: map[string]appconfig.Server{
			"user-test": {
				Address:     "127.0.0.1:12200",
				Project:     "user",
				Protocol:    "bolt",
				TimeoutMS:   5000,
				AppName:     "test",
				Attachments: map[string]string{"tenant": "blue"},
			},
		},
	}
	desc := schema.Description{
		Methods: []schema.Method{{
			Service:    "com.example.api.UserFacade",
			Package:    "com.example.api",
			Imports:    map[string]string{"UserRequest": "com.example.model.UserRequest"},
			Method:     "query",
			Parameters: []schema.Parameter{{Name: "request", Type: "UserRequest"}},
		}},
		Types: map[string]schema.TypeSchema{
			"com.example.model.UserRequest": {
				Type:   "com.example.model.UserRequest",
				Kind:   "class",
				Fields: []schema.Field{{Name: "id", Type: "Long"}},
			},
		},
	}
	service := New(fakeStore{cfg: cfg})
	service.Source = fakeSourceFor(desc)
	plan, err := service.PlanInvocation(context.Background(), InvocationInput{
		Server:         "user-test",
		Service:        "com.example.api.UserFacade",
		Method:         "query",
		NamedArguments: map[string]interface{}{"id": json.Number("5")},
	})
	if err != nil {
		t.Fatalf("PlanInvocation: %v", err)
	}
	if got := plan.Method.ParamTypes; len(got) != 1 || got[0] != "com.example.model.UserRequest" {
		t.Fatalf("paramTypes = %#v", got)
	}
	if plan.Arguments[0].Kind != javavalue.KindObject || plan.Arguments[0].Fields["id"].JavaType != "java.lang.Long" {
		t.Fatalf("arguments = %#v", plan.Arguments)
	}
	req := directRequestFromPlan(plan)
	if req.Attachments["tenant"] != "blue" {
		t.Fatalf("direct request attachments = %#v", req.Attachments)
	}
	plan.Endpoint.Attachments["tenant"] = "mutated"
	if req.Attachments["tenant"] != "blue" {
		t.Fatalf("direct request attachments should be copied, got %#v", req.Attachments)
	}
}

func TestPlanSingleScalarRejectsMisspelledNamedArgument(t *testing.T) {
	cfg := appconfig.Config{
		Projects: map[string]appconfig.Project{"user": {WorkspaceRoot: "/unused"}},
		Servers: map[string]appconfig.Server{"user-test": {
			Address: "127.0.0.1:12200", Project: "user", Protocol: "bolt", TimeoutMS: 5000,
		}},
	}
	desc := schema.Description{Methods: []schema.Method{{
		Service: "com.example.UserFacade", Method: "getUser", Package: "com.example",
		Parameters: []schema.Parameter{{Name: "id", Type: "String"}},
	}}}
	service := New(fakeStore{cfg: cfg})
	service.Source = fakeSourceFor(desc)
	_, err := service.PlanInvocation(context.Background(), InvocationInput{
		Server: "user-test", Service: "com.example.UserFacade", Method: "getUser",
		NamedArguments: map[string]interface{}{"userId": "u1"},
	})
	var de *DomainError
	if !errors.As(err, &de) || de.Kind != ErrArgumentTypeMismatch || !strings.Contains(err.Error(), "missing argument \"id\"") {
		t.Fatalf("err = %v, want missing scalar argument", err)
	}
}

func TestPlanOrderedSchemaMatchNormalizesShortParamTypes(t *testing.T) {
	cfg := appconfig.Config{
		Projects: map[string]appconfig.Project{"user": {WorkspaceRoot: "/unused"}},
		Servers: map[string]appconfig.Server{"user-test": {
			Address: "127.0.0.1:12200", Project: "user", Protocol: "bolt", TimeoutMS: 5000,
		}},
	}
	method := schema.Method{
		Service: "com.example.UserFacade", Method: "save", Package: "com.example",
		Parameters: []schema.Parameter{{Name: "request", Type: "UserRequest"}},
		Imports:    map[string]string{"UserRequest": "com.example.dto.UserRequest"},
	}
	desc := schema.Description{
		Methods: []schema.Method{method},
		Types: map[string]schema.TypeSchema{"com.example.dto.UserRequest": {
			Type: "com.example.dto.UserRequest", Kind: "class",
		}},
	}
	service := New(fakeStore{cfg: cfg})
	service.Source = fakeSourceFor(desc)
	plan, err := service.PlanInvocation(context.Background(), InvocationInput{
		Server: "user-test", Service: method.Service, Method: method.Method,
		ParamTypes: []string{"UserRequest"}, OrderedArguments: []interface{}{map[string]interface{}{}}, HasOrderedArguments: true,
	})
	if err != nil {
		t.Fatalf("PlanInvocation: %v", err)
	}
	if got := plan.Method.ParamTypes; len(got) != 1 || got[0] != "com.example.dto.UserRequest" {
		t.Fatalf("paramTypes = %#v, want resolved FQN", got)
	}
}

func TestPlanInvocationMergesCallAttachmentsOverEndpointDefaults(t *testing.T) {
	cfg := appconfig.Config{
		Projects: map[string]appconfig.Project{
			"user": {WorkspaceRoot: "/path/that/does/not/exist"},
		},
		Servers: map[string]appconfig.Server{
			"user-test": {
				Address:   "127.0.0.1:12200",
				Project:   "user",
				Protocol:  "bolt",
				TimeoutMS: 5000,
				AppName:   "test",
				Attachments: map[string]string{
					"tenant": "blue",
					"source": "config",
				},
			},
		},
	}
	service := New(fakeStore{cfg: cfg})
	callAttachments := map[string]string{
		"tenant":  "green",
		"traceId": "trace-001",
	}
	plan, err := service.PlanInvocation(context.Background(), InvocationInput{
		Server:              "user-test",
		Service:             "com.example.UserService",
		Method:              "getUser",
		ParamTypes:          []string{"java.lang.String"},
		OrderedArguments:    []interface{}{"u001"},
		HasOrderedArguments: true,
		Attachments:         callAttachments,
	})
	if err != nil {
		t.Fatalf("PlanInvocation: %v", err)
	}
	got := plan.Endpoint.Attachments
	if got["tenant"] != "green" || got["source"] != "config" || got["traceId"] != "trace-001" {
		t.Fatalf("merged attachments = %#v", got)
	}
	callAttachments["traceId"] = "mutated"
	server := cfg.Servers["user-test"]
	server.Attachments["source"] = "mutated"
	if got["traceId"] != "trace-001" || got["source"] != "config" {
		t.Fatalf("merged attachments should be copied, got %#v", got)
	}
}

func TestPlanExplicitAddressUsesCallAttachments(t *testing.T) {
	service := New(nil)
	plan, err := service.PlanInvocation(context.Background(), InvocationInput{
		Address:             "127.0.0.1:12200",
		Service:             "com.example.UserService",
		Method:              "getUser",
		ParamTypes:          []string{"java.lang.String"},
		OrderedArguments:    []interface{}{"u001"},
		HasOrderedArguments: true,
		Attachments:         map[string]string{"traceId": "trace-001"},
	})
	if err != nil {
		t.Fatalf("PlanInvocation: %v", err)
	}
	if got := plan.Endpoint.Attachments; got["traceId"] != "trace-001" {
		t.Fatalf("explicit address attachments = %#v", got)
	}
}

func TestPlanExplicitPrimitiveArgumentsSkipSchema(t *testing.T) {
	cfg := appconfig.Config{
		Projects: map[string]appconfig.Project{
			"user": {WorkspaceRoot: "/path/that/does/not/exist"},
		},
		Servers: map[string]appconfig.Server{
			"user-test": {
				Address:   "127.0.0.1:12200",
				Project:   "user",
				Protocol:  "bolt",
				TimeoutMS: 5000,
				AppName:   "test",
			},
		},
	}
	service := New(fakeStore{cfg: cfg})
	plan, err := service.PlanInvocation(context.Background(), InvocationInput{
		Server:              "user-test",
		Service:             "com.example.UserService",
		Method:              "getUser",
		ParamTypes:          []string{"java.lang.String"},
		OrderedArguments:    []interface{}{"u001"},
		HasOrderedArguments: true,
	})
	if err != nil {
		t.Fatalf("PlanInvocation: %v", err)
	}
	if len(plan.Arguments) != 1 || plan.Arguments[0].JavaType != "java.lang.String" {
		t.Fatalf("arguments = %#v", plan.Arguments)
	}
	// The unreadable workspace does not block the call; it only means the
	// publish declarations could not be read, so the default format is used.
	if plan.Serialization.Format != "hessian2" || plan.Serialization.Source != SerializationSourceDefault {
		t.Fatalf("serialization = %#v", plan.Serialization)
	}
	if len(plan.Warnings) != 1 || plan.Warnings[0].Code != WarnDeclarationUnavailable {
		t.Fatalf("warnings = %#v", plan.Warnings)
	}
}

func TestPlanExplicitBoxedScalarAllowsNull(t *testing.T) {
	cfg := appconfig.Config{
		Projects: map[string]appconfig.Project{
			"user": {WorkspaceRoot: "/path/that/does/not/exist"},
		},
		Servers: map[string]appconfig.Server{
			"user-test": {
				Address:   "127.0.0.1:12200",
				Project:   "user",
				Protocol:  "bolt",
				TimeoutMS: 5000,
				AppName:   "test",
			},
		},
	}
	service := New(fakeStore{cfg: cfg})
	plan, err := service.PlanInvocation(context.Background(), InvocationInput{
		Server:              "user-test",
		Service:             "com.example.UserService",
		Method:              "query",
		ParamTypes:          []string{"java.lang.Integer"},
		OrderedArguments:    []interface{}{nil},
		HasOrderedArguments: true,
	})
	if err != nil {
		t.Fatalf("PlanInvocation: %v", err)
	}
	if len(plan.Arguments) != 1 || plan.Arguments[0].JavaType != "java.lang.Integer" || plan.Arguments[0].Scalar != nil {
		t.Fatalf("arguments = %#v", plan.Arguments)
	}
	req := directRequestFromPlan(plan)
	if len(req.Args) != 1 {
		t.Fatalf("direct args = %#v", req.Args)
	}
	tv, ok := req.Args[0].(javavalue.TypedValue)
	if !ok || tv.JavaType != "java.lang.Integer" || tv.Scalar != nil {
		t.Fatalf("direct arg = %#v", req.Args[0])
	}
}

func TestPlanRejectsJavaUtilDateStringBeforeInvoke(t *testing.T) {
	cfg := appconfig.Config{
		Projects: map[string]appconfig.Project{
			"user": {WorkspaceRoot: "/unused"},
		},
		Servers: map[string]appconfig.Server{
			"user-test": {
				Address:   "127.0.0.1:12200",
				Project:   "user",
				Protocol:  "bolt",
				TimeoutMS: 5000,
				AppName:   "test",
			},
		},
	}
	desc := schema.Description{
		Methods: []schema.Method{{
			Service: "com.example.api.AcHotspotBgFacade",
			Package: "com.example.api",
			Imports: map[string]string{
				"AcHotspotBgRequest": "com.example.dto.AcHotspotBgRequest",
			},
			Method:     "save",
			Parameters: []schema.Parameter{{Name: "request", Type: "AcHotspotBgRequest"}},
		}},
		Types: map[string]schema.TypeSchema{
			"com.example.dto.AcHotspotBgRequest": {
				Type: "com.example.dto.AcHotspotBgRequest",
				Kind: "class",
				Fields: []schema.Field{
					{Name: "validStartTime", Type: "Date"},
				},
				Imports: map[string]string{"Date": "java.util.Date"},
			},
		},
	}
	service := New(fakeStore{cfg: cfg})
	service.Source = fakeSourceFor(desc)

	_, err := service.PlanInvocation(context.Background(), InvocationInput{
		Server:  "user-test",
		Service: "com.example.api.AcHotspotBgFacade",
		Method:  "save",
		NamedArguments: map[string]interface{}{
			"validStartTime": "2026-07-01 00:00:00",
		},
	})
	var de *DomainError
	if !errors.As(err, &de) || de.Kind != ErrArgumentTypeMismatch || !strings.Contains(de.Message, "java.util.Date") {
		t.Fatalf("PlanInvocation must reject Date strings before invoke, got %v", err)
	}
}

func TestPlanExplicitAddressValidatesSpecialArgs(t *testing.T) {
	service := New(nil)
	base := InvocationInput{
		Address:             "127.0.0.1:12200",
		Service:             "com.example.Facade",
		Method:              "byDate",
		ParamTypes:          []string{"java.time.LocalDate"},
		HasOrderedArguments: true,
	}

	bad := base
	bad.OrderedArguments = []interface{}{"2024-13-99"}
	_, err := service.PlanInvocation(context.Background(), bad)
	var de *DomainError
	if !errors.As(err, &de) || de.Kind != ErrArgumentTypeMismatch {
		t.Fatalf("malformed LocalDate in explicit-address plan must be ARGUMENT_TYPE_MISMATCH, got %v", err)
	}

	good := base
	good.OrderedArguments = []interface{}{"2024-01-15"}
	plan, err := service.PlanInvocation(context.Background(), good)
	if err != nil {
		t.Fatalf("valid LocalDate must plan: %v", err)
	}
	// App emits a neutral scalar; direct owns the LocalDateHandle wire shape.
	if len(plan.Arguments) != 1 || plan.Arguments[0].Kind != javavalue.KindScalar ||
		plan.Arguments[0].JavaType != "java.time.LocalDate" || plan.Arguments[0].Scalar != "2024-01-15" {
		t.Fatalf("arguments = %#v", plan.Arguments)
	}
}

func TestTypedValueForJavaTypeHasDepthGuard(t *testing.T) {
	types := map[string]schema.TypeSchema{
		"com.example.Node": {
			Type:   "com.example.Node",
			Kind:   "class",
			Fields: []schema.Field{{Name: "next", Type: "Node"}},
		},
	}
	root := map[string]interface{}{}
	current := root
	for i := 0; i < maxTypePlanDepth+16; i++ {
		next := map[string]interface{}{}
		current["next"] = next
		current = next
	}
	got := typedValueForJavaType(root, "com.example.Node", types, 0)
	if got.Kind != javavalue.KindObject {
		t.Fatalf("typed kind = %q", got.Kind)
	}
}
