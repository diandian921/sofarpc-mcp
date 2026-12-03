package app

import (
	"encoding/json"
	"strings"

	"github.com/diandian921/sofarpc-mcp/internal/javavalue"
	"github.com/diandian921/sofarpc-mcp/internal/schema"
)

const javaBigDecimal = "java.math.BigDecimal"

// jsonArguments returns the values to send for an admitted method, in signature
// order. A JSON number bound to BigDecimal is sent as a string of the same
// digits: the target Jackson mapper reads a number with a fraction as a double
// first and rounds it, while it parses a decimal string exactly. Every other
// value is sent as written.
func (a *jsonAdmission) jsonArguments(m schema.Method, raw []interface{}) []interface{} {
	out := make([]interface{}, len(raw))
	for i, value := range raw {
		javaType := ""
		if i < len(m.Parameters) {
			javaType = rpcValueTypeForMethod(m.Parameters[i].Type, m, a.idx.Types)
		}
		out[i] = a.decimalStrings(value, javaType, 0)
	}
	return out
}

// decimalStrings follows value along its declared Java type and replaces each
// number bound to BigDecimal with its literal text. Containers are copied, so
// the caller's input is left unchanged.
func (a *jsonAdmission) decimalStrings(value interface{}, javaType string, depth int) interface{} {
	javaType = strings.TrimSpace(javaType)
	if javaType == "" || depth > maxTypePlanDepth {
		return value
	}
	switch v := value.(type) {
	case json.Number:
		if a.javaLangBase(javavalue.BaseJavaType(javaType)) == javaBigDecimal {
			return v.String()
		}
	case []interface{}:
		elem, ok := a.elementType(javaType)
		if !ok {
			return value
		}
		out := make([]interface{}, len(v))
		for i, child := range v {
			out[i] = a.decimalStrings(child, elem, depth+1)
		}
		return out
	case map[string]interface{}:
		childType := a.memberTypes(javaType)
		if childType == nil {
			return value
		}
		out := make(map[string]interface{}, len(v))
		for name, child := range v {
			out[name] = a.decimalStrings(child, childType(name), depth+1)
		}
		return out
	}
	return value
}

// elementType returns the element type of an array or collection type.
func (a *jsonAdmission) elementType(javaType string) (string, bool) {
	if strings.HasSuffix(javaType, "[]") {
		return strings.TrimSpace(strings.TrimSuffix(javaType, "[]")), true
	}
	args := extractGenericArgs(javaType)
	if jsonCollectionTypes[a.javaLangBase(javavalue.BaseJavaType(javaType))] && len(args) == 1 {
		return args[0], true
	}
	return "", false
}

// memberTypes returns the type of each JSON object key for a map or class
// type, or nil when javaType binds neither.
func (a *jsonAdmission) memberTypes(javaType string) func(name string) string {
	base := a.javaLangBase(javavalue.BaseJavaType(javaType))
	args := extractGenericArgs(javaType)
	if jsonMapTypes[base] && len(args) == 2 {
		return func(string) string { return args[1] }
	}
	if typ, ok := a.idx.Types[base]; ok && typ.Kind == "class" {
		props := a.propertyTypes(typ, args)
		return func(name string) string { return props[name] }
	}
	return nil
}

// propertyTypes maps each writable property of a class and its superclasses to
// its resolved type, with type arguments substituted. A subclass member wins
// over an inherited one of the same name.
func (a *jsonAdmission) propertyTypes(typ schema.TypeSchema, args []string) map[string]string {
	props := map[string]string{}
	subst := map[string]string{}
	for i, tp := range typ.TypeParams {
		if i < len(args) {
			subst[tp] = args[i]
		}
	}
	for depth := 0; depth <= maxTypePlanDepth && typ.Traits != nil; depth++ {
		for _, f := range writableMembers(typ, *typ.Traits) {
			if _, ok := props[f.Name]; !ok {
				props[f.Name] = rpcValueTypeForType(substituteTypeVars(f.Type, subst), typ, a.idx.Types)
			}
		}
		parent, parentArgs, ok := a.superclass(typ, subst)
		if !ok {
			break
		}
		typ, subst = parent, parentArgs
	}
	return props
}

// superclass returns the parent class of typ other than Object, with its type
// variables bound through typ's subst.
func (a *jsonAdmission) superclass(typ schema.TypeSchema, subst map[string]string) (schema.TypeSchema, map[string]string, bool) {
	for _, ref := range typ.Extends {
		if isJavaLangObject(ref) {
			continue
		}
		parent, ok := resolveExtendsType(ref, typ, a.idx.Types)
		if !ok {
			return schema.TypeSchema{}, nil, false
		}
		return parent, parentSubst(ref, parent, typ, a.idx.Types, subst), true
	}
	return schema.TypeSchema{}, nil, false
}

func isJavaLangObject(ref string) bool {
	b := javavalue.BaseJavaType(ref)
	return b == "Object" || b == "java.lang.Object"
}
