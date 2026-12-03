package schema

import (
	"sort"
	"strings"

	"github.com/diandian921/sofarpc-mcp/internal/javaparser"
)

const (
	sofaServiceAnnotationFQN = "com.alipay.sofa.runtime.api.annotation.SofaService"
	sofaAnnotationPackage    = "com.alipay.sofa.runtime.api.annotation"
	jacksonAnnotationPrefix  = "com.fasterxml.jackson."
	defaultSofaBindingType   = "jvm"
)

// Reasons a PublishDeclaration cannot be attributed to an interface or read.
const (
	UnresolvedFactoryMethod     = "factory-method"
	UnresolvedAbstractClass     = "abstract-class"
	UnresolvedArgs              = "annotation-arguments-unreadable"
	UnresolvedInterfaceType     = "interface-type-unreadable"
	UnresolvedNoDirectInterface = "class-published-without-interface"
	UnresolvedManyInterfaces    = "multiple-direct-interfaces"
	UnresolvedUniqueID          = "unique-id-unreadable"
	UnresolvedBindings          = "bindings-unreadable"
)

// PublishDeclaration is one SOFABoot @SofaService annotation found in source.
// Interface is the resolved interface FQN when it can be determined.
// Unresolved names why the declaration cannot be attributed or read; such a
// declaration never decides a format.
type PublishDeclaration struct {
	Interface      string           `json:"interface,omitempty"`
	Implementation string           `json:"implementation"`
	SourceFile     string           `json:"sourceFile"`
	Line           int              `json:"line"`
	UniqueID       string           `json:"uniqueId,omitempty"`
	Bindings       []PublishBinding `json:"bindings,omitempty"`
	Unresolved     string           `json:"unresolved,omitempty"`
}

// PublishBinding is one @SofaServiceBinding. SerializeType is the literal value
// as written, empty when omitted. Unresolved is set when an element is not a
// string literal.
type PublishBinding struct {
	BindingType   string `json:"bindingType"`
	SerializeType string `json:"serializeType,omitempty"`
	Unresolved    bool   `json:"unresolved,omitempty"`
}

// TypeTraits holds the facts JSON argument admission needs about a class, enum
// or record beyond its indexed fields: whether it is abstract, the resolved
// annotations written anywhere in its declaration (type, fields, methods,
// constructors, parameters, enum constants), its setters, which can be
// properties without a backing field, and its transient instance fields, which
// stay properties when an accessor exists.
type TypeTraits struct {
	Abstract    bool     `json:"abstract,omitempty"`
	Annotations []string `json:"annotations,omitempty"`
	Setters     []Field  `json:"setters,omitempty"`
	Transient   []Field  `json:"transient,omitempty"`
}

// adaptPublishInfo extracts the @SofaService declarations of one compilation unit.
func adaptPublishInfo(cu *javaparser.CompilationUnit, sourcePath string, topLevelFQNs map[string]bool) []PublishDeclaration {
	if cu == nil || cu.Package == nil || len(cu.Types) == 0 {
		return nil
	}
	r := newSourceResolver(cu, topLevelFQNs)
	var decls []PublishDeclaration
	var walk func(types []javaparser.TypeDecl, enclosing string)
	walk = func(types []javaparser.TypeDecl, enclosing string) {
		for i := range types {
			t := &types[i]
			fqn := enclosing + "." + t.Name
			if t.Kind == javaparser.TypeKindClass {
				decls = append(decls, classDeclarations(t, fqn, sourcePath, r)...)
			}
			walk(t.NestedTypes, fqn)
		}
	}
	walk(cu.Types, cu.Package.Name)
	return decls
}

func classDeclarations(t *javaparser.TypeDecl, fqn, sourcePath string, r sourceResolver) []PublishDeclaration {
	var out []PublishDeclaration
	for _, ann := range t.Annotations {
		if !r.isSofaService(ann.Name) {
			continue
		}
		decl := readSofaService(ann, fqn, sourcePath, r)
		// Without a readable interfaceType the declaration belongs to the single
		// direct interface, even when another element cannot be read, so the
		// unreadable declaration is still reported for that interface.
		if decl.Interface == "" && decl.Unresolved != UnresolvedInterfaceType {
			iface, reason := r.directInterface(t.Implements)
			decl.Interface = iface
			if decl.Unresolved == "" {
				decl.Unresolved = reason
			}
		}
		if decl.Unresolved == "" && hasModifierWord(t.Modifiers, "abstract") {
			decl.Unresolved = UnresolvedAbstractClass
		}
		out = append(out, decl)
	}
	for _, m := range t.Methods {
		for _, ann := range m.Annotations {
			if !r.isSofaService(ann.Name) {
				continue
			}
			decl := readSofaService(ann, fqn+"#"+m.Name, sourcePath, r)
			if decl.Interface == "" {
				decl.Interface = r.typeFQN(m.ReturnType.Name)
			}
			decl.Unresolved = UnresolvedFactoryMethod
			out = append(out, decl)
		}
	}
	return out
}

func readSofaService(ann javaparser.Annotation, implementation, sourcePath string, r sourceResolver) PublishDeclaration {
	decl := PublishDeclaration{Implementation: implementation, SourceFile: sourcePath, Line: ann.Pos.Line}
	if ann.ArgsUnparsed {
		decl.Unresolved = UnresolvedArgs
		return decl
	}
	if v, ok := ann.Element("interfaceType"); ok {
		switch {
		case v.Kind == javaparser.AnnotationValueClass && v.Text != "void":
			decl.Interface = r.typeFQN(v.Text)
		case v.Kind == javaparser.AnnotationValueClass:
		default:
			decl.Unresolved = UnresolvedInterfaceType
			return decl
		}
	}
	if v, ok := ann.Element("uniqueId"); ok {
		if v.Kind != javaparser.AnnotationValueString {
			decl.Unresolved = UnresolvedUniqueID
			return decl
		}
		decl.UniqueID = v.Text
	}
	bindings, ok := readBindings(ann)
	if !ok {
		decl.Unresolved = UnresolvedBindings
		return decl
	}
	decl.Bindings = bindings
	return decl
}

func readBindings(ann javaparser.Annotation) ([]PublishBinding, bool) {
	v, ok := ann.Element("bindings")
	if !ok {
		return []PublishBinding{{BindingType: defaultSofaBindingType}}, true
	}
	items := []javaparser.AnnotationValue{v}
	if v.Kind == javaparser.AnnotationValueArray {
		items = v.Items
	}
	out := make([]PublishBinding, 0, len(items))
	for _, item := range items {
		if item.Kind != javaparser.AnnotationValueAnnotation || item.Annotation == nil || item.Annotation.ArgsUnparsed {
			return nil, false
		}
		out = append(out, readBinding(*item.Annotation))
	}
	return out, true
}

func readBinding(ann javaparser.Annotation) PublishBinding {
	b := PublishBinding{BindingType: defaultSofaBindingType}
	if v, ok := ann.Element("bindingType"); ok {
		if v.Kind != javaparser.AnnotationValueString {
			b.Unresolved = true
		} else {
			b.BindingType = v.Text
		}
	}
	if v, ok := ann.Element("serializeType"); ok {
		if v.Kind != javaparser.AnnotationValueString {
			b.Unresolved = true
		} else {
			b.SerializeType = v.Text
		}
	}
	return b
}

// buildTypeTraits collects annotations from every member, not only from fields
// and setters: Jackson merges annotations across a property's field, getter and
// setter, and factory methods, any-setters and enum constants also change how
// input binds.
func buildTypeTraits(t *javaparser.TypeDecl, r sourceResolver) TypeTraits {
	traits := TypeTraits{Abstract: hasModifierWord(t.Modifiers, "abstract")}
	names := map[string]bool{}
	add := func(anns []javaparser.Annotation) {
		for _, a := range anns {
			names[r.annotationFQN(a.Name)] = true
		}
	}
	add(t.Annotations)
	for _, f := range t.Fields {
		if hasModifierWord(f.Modifiers, "static") {
			continue
		}
		add(f.Annotations)
		if hasModifierWord(f.Modifiers, "transient") {
			traits.Transient = append(traits.Transient, Field{Name: f.Name, Type: typeRefToString(f.Type)})
		}
	}
	for _, ev := range t.EnumValues {
		add(ev.Annotations)
	}
	for _, m := range t.Methods {
		add(m.Annotations)
		for _, p := range m.Params {
			add(p.Annotations)
		}
		if m.IsConstructor {
			continue
		}
		if name, ok := setterProperty(m); ok {
			traits.Setters = append(traits.Setters, Field{Name: name, Type: typeRefToString(m.Params[0].Type)})
		}
	}
	if len(names) > 0 {
		traits.Annotations = make([]string, 0, len(names))
		for n := range names {
			traits.Annotations = append(traits.Annotations, n)
		}
		sort.Strings(traits.Annotations)
	}
	return traits
}

// setterProperty recognizes an instance method `setX(T)` and returns the
// property name with its first letter lowered.
func setterProperty(m javaparser.MethodDecl) (string, bool) {
	if hasModifierWord(m.Modifiers, "static") || len(m.Params) != 1 || len(m.Name) <= 3 || !strings.HasPrefix(m.Name, "set") {
		return "", false
	}
	rest := m.Name[3:]
	if rest[0] < 'A' || rest[0] > 'Z' {
		return "", false
	}
	return strings.ToLower(rest[:1]) + rest[1:], true
}

func hasModifierWord(mods []string, want string) bool {
	for _, m := range mods {
		if m == want {
			return true
		}
	}
	return false
}

// sourceResolver resolves simple type and annotation names written in one file.
type sourceResolver struct {
	pkg       string
	imports   map[string]string
	wildcards []string
}

func newSourceResolver(cu *javaparser.CompilationUnit, topLevelFQNs map[string]bool) sourceResolver {
	r := sourceResolver{pkg: cu.Package.Name, imports: extractImports(cu.Imports, topLevelFQNs)}
	for _, imp := range cu.Imports {
		if imp.Wildcard && !imp.Static {
			r.wildcards = append(r.wildcards, imp.Path)
		}
	}
	return r
}

func (r sourceResolver) isSofaService(name string) bool {
	if name == sofaServiceAnnotationFQN {
		return true
	}
	if name != "SofaService" {
		return false
	}
	if fqn, ok := r.imports[name]; ok {
		return fqn == sofaServiceAnnotationFQN
	}
	for _, w := range r.wildcards {
		if w == sofaAnnotationPackage {
			return true
		}
	}
	return false
}

// annotationFQN resolves an annotation name. A simple name that is not
// imported explicitly and is named like a Jackson annotation resolves into a
// wildcard-imported Jackson package when the file has one, so Jackson
// annotations are recognized either way. The package chosen among several
// Jackson wildcards may be wrong; callers compare Jackson annotations by
// simple name.
func (r sourceResolver) annotationFQN(name string) string {
	if strings.Contains(name, ".") {
		return name
	}
	if fqn, ok := r.imports[name]; ok {
		return fqn
	}
	if !jacksonAnnotationName(name) {
		return name
	}
	for _, w := range r.wildcards {
		if strings.HasPrefix(w+".", jacksonAnnotationPrefix) {
			return w + "." + name
		}
	}
	return name
}

// jacksonAnnotationName reports whether a simple name follows the naming of
// Jackson's annotations: JsonX, JacksonX, or databind's EnumNaming.
func jacksonAnnotationName(name string) bool {
	return strings.HasPrefix(name, "Json") || strings.HasPrefix(name, "Jackson") || name == "EnumNaming"
}

// typeFQN resolves a type name as written (no generics) to an FQN: explicit or
// project wildcard imports first, then the file's package. A dotted name whose
// first segment is imported is treated as a nested type of that import.
func (r sourceResolver) typeFQN(name string) string {
	name = strings.TrimSpace(name)
	if i := strings.Index(name, "<"); i >= 0 {
		name = strings.TrimSpace(name[:i])
	}
	if name == "" {
		return ""
	}
	if dot := strings.Index(name, "."); dot > 0 {
		if fqn, ok := r.imports[name[:dot]]; ok {
			return fqn + name[dot:]
		}
		return name
	}
	if fqn, ok := r.imports[name]; ok {
		return fqn
	}
	return r.pkg + "." + name
}

// directInterface applies SOFABoot's rule for an omitted interfaceType: the
// single directly implemented interface. Zero or several are not attributable.
func (r sourceResolver) directInterface(implements []javaparser.TypeRef) (string, string) {
	switch len(implements) {
	case 0:
		return "", UnresolvedNoDirectInterface
	case 1:
		return r.typeFQN(implements[0].Name), ""
	default:
		return "", UnresolvedManyInterfaces
	}
}
