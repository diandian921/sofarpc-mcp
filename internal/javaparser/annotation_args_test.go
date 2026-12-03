package javaparser

import "testing"

func parseClassAnnotations(t *testing.T, src string) []Annotation {
	t.Helper()
	cu, err := Parse([]byte(src), "A.java")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(cu.Types) != 1 {
		t.Fatalf("types = %d, want 1", len(cu.Types))
	}
	return cu.Types[0].Annotations
}

func TestAnnotationArgsSofaServiceShape(t *testing.T) {
	anns := parseClassAnnotations(t, `package p;
@Slf4j
@SofaService(interfaceType = FileSystemService.class, bindings = {@SofaServiceBinding(bindingType = "bolt", serializeType = "json")})
public class Impl implements FileSystemService {}
`)
	if len(anns) != 2 {
		t.Fatalf("annotations = %d, want 2", len(anns))
	}
	if anns[0].ArgsUnparsed || anns[0].Args != nil {
		t.Errorf("marker annotation got args: %+v", anns[0])
	}
	sofa := anns[1]
	if sofa.ArgsUnparsed || len(sofa.Args) == 0 {
		t.Fatalf("SofaService args not parsed: %+v", sofa)
	}
	iface, ok := sofa.Element("interfaceType")
	if !ok || iface.Kind != AnnotationValueClass || iface.Text != "FileSystemService" {
		t.Errorf("interfaceType = %+v, %v", iface, ok)
	}
	bindings, ok := sofa.Element("bindings")
	if !ok || bindings.Kind != AnnotationValueArray || len(bindings.Items) != 1 {
		t.Fatalf("bindings = %+v, %v", bindings, ok)
	}
	nested := bindings.Items[0]
	if nested.Kind != AnnotationValueAnnotation || nested.Annotation.Name != "SofaServiceBinding" {
		t.Fatalf("binding item = %+v", nested)
	}
	bt, _ := nested.Annotation.Element("bindingType")
	st, _ := nested.Annotation.Element("serializeType")
	if bt.Kind != AnnotationValueString || bt.Text != "bolt" || st.Kind != AnnotationValueString || st.Text != "json" {
		t.Errorf("binding elements = %+v / %+v", bt, st)
	}
}

func TestAnnotationArgsValueForms(t *testing.T) {
	anns := parseClassAnnotations(t, `package p;
@A("x")
@B(value = Consts.NAME)
@C(type = int[].class, other = a.b.Outer.Inner.class)
@D(n = 3, flag = true, empty = {})
@E(single = @F)
@G(expr = "a" + "b", call = foo(1, 2))
@H(s = "line\nbreakA")
class X {}
`)
	get := func(i int, name string) AnnotationValue {
		t.Helper()
		v, ok := anns[i].Element(name)
		if !ok {
			t.Fatalf("annotation %s missing element %s: %+v", anns[i].Name, name, anns[i])
		}
		return v
	}
	if v := get(0, "value"); v.Kind != AnnotationValueString || v.Text != "x" {
		t.Errorf("@A value = %+v", v)
	}
	if v := get(1, "value"); v.Kind != AnnotationValueExpr || v.Text != "Consts . NAME" {
		t.Errorf("@B value = %+v", v)
	}
	if v := get(2, "type"); v.Kind != AnnotationValueClass || v.Text != "int[]" {
		t.Errorf("@C type = %+v", v)
	}
	if v := get(2, "other"); v.Kind != AnnotationValueClass || v.Text != "a.b.Outer.Inner" {
		t.Errorf("@C other = %+v", v)
	}
	if v := get(3, "n"); v.Kind != AnnotationValueExpr || v.Text != "3" {
		t.Errorf("@D n = %+v", v)
	}
	if v := get(3, "flag"); v.Kind != AnnotationValueExpr || v.Text != "true" {
		t.Errorf("@D flag = %+v", v)
	}
	if v := get(3, "empty"); v.Kind != AnnotationValueArray || len(v.Items) != 0 {
		t.Errorf("@D empty = %+v", v)
	}
	if v := get(4, "single"); v.Kind != AnnotationValueAnnotation || v.Annotation.Name != "F" {
		t.Errorf("@E single = %+v", v)
	}
	if v := get(5, "expr"); v.Kind != AnnotationValueExpr || v.Text != `"a" + "b"` {
		t.Errorf("@G expr = %+v", v)
	}
	if v := get(5, "call"); v.Kind != AnnotationValueExpr {
		t.Errorf("@G call = %+v", v)
	}
	if v := get(6, "s"); v.Kind != AnnotationValueString || v.Text != "line\nbreakA" {
		t.Errorf("@H s = %+v", v)
	}
}

func TestAnnotationArgsUnparsableFallsBackToSkip(t *testing.T) {
	cu, err := Parse([]byte(`package p;
@Weird(x = { 1, @ })
public class X {
  private String name;
}
`), "X.java")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	typ := cu.Types[0]
	if len(typ.Annotations) != 1 || !typ.Annotations[0].ArgsUnparsed || typ.Annotations[0].Args != nil {
		t.Fatalf("annotation = %+v", typ.Annotations)
	}
	if len(typ.Fields) != 1 || typ.Fields[0].Name != "name" {
		t.Errorf("fields after fallback = %+v", typ.Fields)
	}
}

func TestAnnotationArgsOnMembersKeepMemberParsing(t *testing.T) {
	cu, err := Parse([]byte(`package p;
public class X {
  @JsonProperty(value = "n", required = true) private String name;
  @Bean @SofaService(interfaceType = Svc.class) public Svc svc() { return null; }
  public void setName(@NotNull(message = "m") String name) {}
}
`), "X.java")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	typ := cu.Types[0]
	if len(typ.Fields) != 1 || typ.Fields[0].Annotations[0].Name != "JsonProperty" {
		t.Fatalf("fields = %+v", typ.Fields)
	}
	if v, ok := typ.Fields[0].Annotations[0].Element("value"); !ok || v.Text != "n" {
		t.Errorf("field annotation value = %+v", v)
	}
	if len(typ.Methods) != 2 || typ.Methods[0].Name != "svc" || typ.Methods[1].Name != "setName" {
		t.Fatalf("methods = %+v", typ.Methods)
	}
	if v, ok := typ.Methods[0].Annotations[1].Element("interfaceType"); !ok || v.Kind != AnnotationValueClass || v.Text != "Svc" {
		t.Errorf("method annotation = %+v", typ.Methods[0].Annotations)
	}
}
