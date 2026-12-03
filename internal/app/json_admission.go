package app

import (
	"fmt"
	"sort"
	"strings"

	"github.com/diandian921/sofarpc-mcp/internal/javavalue"
	"github.com/diandian921/sofarpc-mcp/internal/schema"
)

// jsonScalarTypes are JDK types the target Jackson mapper binds from plain JSON
// scalars without extra modules.
var jsonScalarTypes = map[string]bool{
	"java.lang.String": true, "java.lang.Boolean": true, "java.lang.Byte": true, "java.lang.Short": true,
	"java.lang.Integer": true, "java.lang.Long": true, "java.lang.Float": true, "java.lang.Double": true,
	"java.lang.Character": true, "java.math.BigDecimal": true, "java.math.BigInteger": true,
	"java.util.Date": true, "java.util.UUID": true, "java.net.URL": true, "java.net.URI": true,
}

var jsonCollectionTypes = map[string]bool{
	"java.util.List": true, "java.util.ArrayList": true, "java.util.LinkedList": true,
	"java.util.Collection": true, "java.util.Set": true, "java.util.HashSet": true,
	"java.util.LinkedHashSet": true, "java.util.TreeSet": true,
}

var jsonMapTypes = map[string]bool{
	"java.util.Map": true, "java.util.HashMap": true, "java.util.LinkedHashMap": true, "java.util.TreeMap": true,
}

var jsonMapKeyTypes = map[string]bool{
	"java.lang.String": true, "java.lang.Integer": true, "java.lang.Long": true,
	"java.lang.Short": true, "java.lang.Byte": true,
}

// jacksonBindingNeutral are simple names of Jackson annotations that only
// affect serialization, so they do not change how a request argument binds.
// Simple names are unique across Jackson's packages.
var jacksonBindingNeutral = map[string]bool{
	"JsonInclude":       true,
	"JsonPropertyOrder": true,
	"JsonRawValue":      true,
	"JsonSerialize":     true,
}

// javaLangSimpleNames are java.lang types a source file uses without import;
// the planner's resolver qualifies them into the file's package, so admission
// maps them back before deciding.
var javaLangSimpleNames = map[string]bool{
	"Object": true, "Number": true, "Comparable": true, "CharSequence": true, "Iterable": true,
	"Cloneable": true, "Enum": true, "Record": true, "Void": true,
}

// jsonAdmission decides whether one method can be called with JSON. JSON
// dispatches by method name and binds each argument to the declared generic
// type, so admission requires a unique method across the interface hierarchy, a
// determinable non-void return type, and argument types that bind without
// guessing.
type jsonAdmission struct {
	idx *schema.Index
}

// reject returns the reason a method is not admitted.
func reject(format string, args ...interface{}) error {
	return fmt.Errorf(format, args...)
}

func newJSONAdmission(idx *schema.Index) *jsonAdmission {
	return &jsonAdmission{idx: idx}
}

// admit returns the method when service.method may be called with JSON.
// paramTypes, when non-empty, must match the method's only signature.
func (a *jsonAdmission) admit(service, method string, paramTypes []string) (schema.Method, error) {
	m, err := a.uniqueMethod(service, method)
	if err != nil {
		return schema.Method{}, err
	}
	if err := a.checkReturnType(m); err != nil {
		return schema.Method{}, err
	}
	for _, p := range m.Parameters {
		if usesTypeVariable(p.Type, m.TypeParams) {
			return schema.Method{}, reject("parameter %s has type %s, which uses a type variable", p.Name, p.Type)
		}
	}
	if len(paramTypes) > 0 && !sameParamTypes(m, paramTypes) {
		return schema.Method{}, reject("paramTypes %v do not match the only declared signature %s", paramTypes, methodSignatures([]schema.Method{m}))
	}
	for _, p := range m.Parameters {
		resolved := rpcValueTypeForMethod(p.Type, m, a.idx.Types)
		if err := a.checkInput(resolved, p.Name, map[string]string{}); err != nil {
			return schema.Method{}, err
		}
	}
	return m, nil
}

// uniqueMethod collects every method named method on the service interface and
// all reachable parent interfaces; JSON needs exactly one.
func (a *jsonAdmission) uniqueMethod(service, method string) (schema.Method, error) {
	root, ok := a.idx.Types[service]
	if !ok || root.Kind != "interface" {
		return schema.Method{}, reject("no local source for service interface %s", service)
	}
	if len(root.TypeParams) > 0 {
		return schema.Method{}, reject("service interface %s is generic; the server may resolve methods on the implementation class", service)
	}
	var found []schema.Method
	seen := map[string]bool{}
	queue := []schema.TypeSchema{root}
	for len(queue) > 0 {
		iface := queue[0]
		queue = queue[1:]
		if seen[iface.Type] {
			continue
		}
		seen[iface.Type] = true
		if err := a.checkSourceComplete(iface); err != nil {
			return schema.Method{}, err
		}
		if !a.idx.MethodInterfaces[iface.Type] {
			return schema.Method{}, reject("methods of interface %s are not indexed: it is not the first interface in %s", iface.Type, iface.SourceFile)
		}
		for _, m := range a.idx.Methods {
			if m.Service == iface.Type && m.Method == method {
				found = append(found, m)
			}
		}
		for _, ref := range iface.Extends {
			parent, ok := resolveExtendsType(ref, iface, a.idx.Types)
			if !ok || parent.Kind != "interface" {
				return schema.Method{}, reject("parent interface %s of %s has no local source", ref, iface.Type)
			}
			queue = append(queue, parent)
		}
	}
	switch len(found) {
	case 0:
		return schema.Method{}, reject("method %s is not declared on %s or its parent interfaces", method, service)
	case 1:
		return found[0], nil
	default:
		return schema.Method{}, reject("JSON dispatches by method name and %s has %d declarations: %s", method, len(found), methodSignatures(found))
	}
}

func (a *jsonAdmission) checkSourceComplete(t schema.TypeSchema) error {
	if files := a.idx.DuplicateTypes[t.Type]; len(files) > 0 {
		return reject("type %s is defined in %d source files", t.Type, len(files))
	}
	if a.idx.PartialSources[t.SourceFile] {
		return reject("source of %s was only partially parsed", t.Type)
	}
	return nil
}

// traitsOf returns the admission facts of a class or enum. A type without them
// is not admitted rather than treated as plain.
func traitsOf(typ schema.TypeSchema, path string) (schema.TypeTraits, error) {
	if typ.Traits == nil {
		return schema.TypeTraits{}, reject("%s: no admission facts are indexed for type %s", path, typ.Type)
	}
	return *typ.Traits, nil
}

func (a *jsonAdmission) checkReturnType(m schema.Method) error {
	ret := strings.TrimSpace(m.ReturnType)
	if ret == "void" {
		return reject("method %s returns void, which the Java JSON codec rejects", m.Method)
	}
	if ret == "" || usesTypeVariable(ret, m.TypeParams) {
		return reject("return type %q of %s is not determinable", ret, m.Method)
	}
	return nil
}

// checkInput walks one argument type. visiting maps a DTO base type on the
// current path to the full type it was entered with, so recursion with the
// same arguments stops and recursion with changing arguments is rejected.
func (a *jsonAdmission) checkInput(t, path string, visiting map[string]string) error {
	t = strings.TrimSpace(t)
	if t == "" || t == "?" || strings.HasPrefix(t, "? ") {
		return reject("%s has wildcard or unknown type %q", path, t)
	}
	if strings.HasSuffix(t, "[]") {
		elem := strings.TrimSpace(strings.TrimSuffix(t, "[]"))
		if elem == "byte" {
			return nil
		}
		return a.checkInput(elem, path+"[]", visiting)
	}
	base := javavalue.BaseJavaType(t)
	args := extractGenericArgs(t)
	base = a.javaLangBase(base)
	switch {
	case isPrimitiveRPCType(base) && base != "void":
		return nil
	case jsonScalarTypes[base]:
		return nil
	case base == "java.lang.Object" || base == "java.io.Serializable":
		return reject("%s is declared as %s; the server would bind any JSON value to a Map or List", path, base)
	case jsonCollectionTypes[base]:
		if len(args) != 1 {
			return reject("%s is a raw %s; JSON elements would bind as Maps", path, base)
		}
		return a.checkInput(args[0], path+"[]", visiting)
	case jsonMapTypes[base]:
		if len(args) != 2 {
			return reject("%s is a raw %s; JSON values would bind untyped", path, base)
		}
		if err := a.checkMapKey(args[0], path); err != nil {
			return err
		}
		return a.checkInput(args[1], path+"{}", visiting)
	}
	typ, ok := a.idx.Types[base]
	if !ok {
		if isLikelyTypeVariable(base) {
			return reject("%s has unbound type variable %s", path, base)
		}
		return reject("%s has type %s, which has no local source and is not a supported JDK type", path, base)
	}
	return a.checkDTO(typ, t, args, path, visiting)
}

func (a *jsonAdmission) checkMapKey(key, path string) error {
	key = strings.TrimSpace(key)
	base := a.javaLangBase(javavalue.BaseJavaType(key))
	if jsonMapKeyTypes[base] {
		return nil
	}
	if typ, ok := a.idx.Types[base]; ok && typ.Kind == "enum" {
		return a.checkEnum(typ, path)
	}
	return reject("%s has map key type %s, which is not a string, integer or enum", path, key)
}

// checkEnum admits an enum that Jackson binds by constant name, as a value or
// as a map key.
func (a *jsonAdmission) checkEnum(typ schema.TypeSchema, path string) error {
	if err := a.checkSourceComplete(typ); err != nil {
		return err
	}
	traits, err := traitsOf(typ, path)
	if err != nil {
		return err
	}
	if ann := bindingAnnotation(traits.Annotations); ann != "" {
		return reject("%s: enum %s uses %s, which changes how Jackson binds it", path, typ.Type, ann)
	}
	return nil
}

func (a *jsonAdmission) checkDTO(typ schema.TypeSchema, full string, args []string, path string, visiting map[string]string) error {
	if typ.Kind == "enum" {
		return a.checkEnum(typ, path)
	}
	if err := a.checkSourceComplete(typ); err != nil {
		return err
	}
	if typ.Kind != "class" {
		return reject("%s has type %s (%s), which Jackson cannot instantiate from plain JSON", path, typ.Type, typ.Kind)
	}
	traits, err := traitsOf(typ, path)
	if err != nil {
		return err
	}
	if traits.Abstract {
		return reject("%s has abstract type %s", path, typ.Type)
	}
	if prev, ok := visiting[typ.Type]; ok {
		if prev == full {
			return nil
		}
		return reject("%s recurses into %s with changing type arguments (%s, then %s)", path, typ.Type, prev, full)
	}
	if len(typ.TypeParams) != len(args) {
		return reject("%s uses generic type %s without its type arguments", path, typ.Type)
	}
	visiting[typ.Type] = full
	defer delete(visiting, typ.Type)
	subst := map[string]string{}
	for i, tp := range typ.TypeParams {
		subst[tp] = args[i]
	}
	return a.checkClassMembers(typ, subst, path, visiting, map[*schema.TypeTraits]bool{})
}

// writableMembers lists the members Jackson can write on one class: setters,
// then instance fields, then transient fields. All fields count as writable:
// Jackson can reach private fields through setters, Lombok accessors or getter
// inference, and a transient field stays a property when it has an accessor.
// Setters come first because Jackson binds through a setter over a field of the
// same name.
func writableMembers(typ schema.TypeSchema, traits schema.TypeTraits) []schema.Field {
	members := append([]schema.Field(nil), traits.Setters...)
	members = append(members, typ.Fields...)
	return append(members, traits.Transient...)
}

// checkClassMembers checks every writable member of a class and its
// superclasses. seen tells declarations apart by their traits record, because
// nested classes of one file can share Type.
func (a *jsonAdmission) checkClassMembers(typ schema.TypeSchema, subst map[string]string, path string, visiting map[string]string, seen map[*schema.TypeTraits]bool) error {
	if err := a.checkSourceComplete(typ); err != nil {
		return err
	}
	traits, err := traitsOf(typ, path)
	if err != nil {
		return err
	}
	if seen[typ.Traits] {
		return nil
	}
	seen[typ.Traits] = true
	if ann := bindingAnnotation(traits.Annotations); ann != "" {
		return reject("%s: type %s uses %s, which changes how Jackson binds it", path, typ.Type, ann)
	}
	for _, f := range writableMembers(typ, traits) {
		ft := f.Type
		if len(subst) > 0 {
			ft = substituteTypeVars(ft, subst)
		}
		if usesTypeVariable(ft, typ.TypeParams) {
			return reject("%s.%s has unbound type variable in %s", path, f.Name, f.Type)
		}
		resolved := rpcValueTypeForType(ft, typ, a.idx.Types)
		if err := a.checkInput(resolved, path+"."+f.Name, visiting); err != nil {
			return err
		}
	}
	for _, ref := range typ.Extends {
		if isJavaLangObject(ref) {
			continue
		}
		parent, ok := resolveExtendsType(ref, typ, a.idx.Types)
		if !ok {
			return reject("%s: parent class %s of %s has no local source", path, ref, typ.Type)
		}
		if err := a.checkClassMembers(parent, parentSubst(ref, parent, typ, a.idx.Types, subst), path, visiting, seen); err != nil {
			return err
		}
	}
	return nil
}

func (a *jsonAdmission) javaLangBase(base string) string {
	if _, ok := a.idx.Types[base]; ok {
		return base
	}
	simple := base
	if i := strings.LastIndex(base, "."); i >= 0 {
		simple = base[i+1:]
	}
	if javaLangSimpleNames[simple] {
		return "java.lang." + simple
	}
	return base
}

func bindingAnnotation(annotations []string) string {
	var found []string
	for _, a := range annotations {
		if !strings.HasPrefix(a, "com.fasterxml.jackson.") {
			continue
		}
		if !jacksonBindingNeutral[a[strings.LastIndex(a, ".")+1:]] {
			found = append(found, a)
		}
	}
	if len(found) == 0 {
		return ""
	}
	sort.Strings(found)
	return found[0]
}

// usesTypeVariable reports whether a source type string references one of the
// declared type variable names.
func usesTypeVariable(typ string, typeParams []string) bool {
	if len(typeParams) == 0 {
		return false
	}
	params := make(map[string]bool, len(typeParams))
	for _, p := range typeParams {
		params[p] = true
	}
	var cur strings.Builder
	flush := func() bool {
		hit := params[cur.String()]
		cur.Reset()
		return hit
	}
	for _, r := range typ {
		if isIdentRune(r) || r == '.' {
			cur.WriteRune(r)
			continue
		}
		if flush() {
			return true
		}
	}
	return flush()
}
