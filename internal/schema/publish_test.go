package schema

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const sofaImports = `import com.alipay.sofa.runtime.api.annotation.SofaService;
import com.alipay.sofa.runtime.api.annotation.SofaServiceBinding;
`

func buildPublishIndex(t *testing.T, files map[string]string) *Index {
	t.Helper()
	workspace := t.TempDir()
	for rel, body := range files {
		mustWriteFile(t, filepath.Join(workspace, "src/main/java", rel), body)
	}
	idx, err := BuildIndex(Project{Name: "p", WorkspaceRoot: workspace})
	if err != nil {
		t.Fatalf("BuildIndex: %v", err)
	}
	return idx
}

func TestSelectDeclaredFormatTable(t *testing.T) {
	facade := `package com.x.api;
public interface Svc { String a(); }
`
	other := `package com.x.api;
public interface Other { String b(); }
`
	impl := func(annotation, implements string) string {
		return "package com.x.impl;\nimport com.x.api.Svc;\nimport com.x.api.Other;\n" + sofaImports +
			annotation + "\npublic class SvcImpl " + implements + " {}\n"
	}
	cases := []struct {
		name       string
		impl       string
		extra      map[string]string
		wantStatus string
		wantFormat string
	}{
		{"explicit json", impl(`@SofaService(interfaceType = Svc.class, bindings = {@SofaServiceBinding(bindingType = "bolt", serializeType = "json")})`, "implements Svc"), nil, DeclaredFormatDeclared, FormatJSON},
		{"single binding without braces", impl(`@SofaService(interfaceType = Svc.class, bindings = @SofaServiceBinding(bindingType = "bolt", serializeType = "json"))`, "implements Svc"), nil, DeclaredFormatDeclared, FormatJSON},
		{"omitted interface single implements", impl(`@SofaService(bindings = {@SofaServiceBinding(bindingType = "bolt", serializeType = "json")})`, "implements Svc"), nil, DeclaredFormatDeclared, FormatJSON},
		{"hessian alias", impl(`@SofaService(interfaceType = Svc.class, bindings = {@SofaServiceBinding(bindingType = "bolt", serializeType = "hessian")})`, "implements Svc"), nil, DeclaredFormatDeclared, FormatHessian2},
		{"bolt without format", impl(`@SofaService(interfaceType = Svc.class, bindings = {@SofaServiceBinding(bindingType = "bolt")})`, "implements Svc"), nil, DeclaredFormatUnspecified, ""},
		{"jvm only", impl(`@SofaService(interfaceType = Svc.class)`, "implements Svc"), nil, DeclaredFormatNone, ""},
		{"protobuf", impl(`@SofaService(interfaceType = Svc.class, bindings = {@SofaServiceBinding(bindingType = "bolt", serializeType = "protobuf")})`, "implements Svc"), nil, DeclaredFormatUnsupported, ""},
		{"upper-case JSON", impl(`@SofaService(interfaceType = Svc.class, bindings = {@SofaServiceBinding(bindingType = "bolt", serializeType = "JSON")})`, "implements Svc"), nil, DeclaredFormatUnsupported, ""},
		{"constant serializeType", impl(`@SofaService(interfaceType = Svc.class, bindings = {@SofaServiceBinding(bindingType = "bolt", serializeType = Consts.JSON)})`, "implements Svc"), nil, DeclaredFormatUnresolved, ""},
		{"many interfaces omitted type", impl(`@SofaService(bindings = {@SofaServiceBinding(bindingType = "bolt", serializeType = "json")})`, "implements Svc, Other"), nil, DeclaredFormatNone, ""},
		{"unique id only", impl(`@SofaService(interfaceType = Svc.class, uniqueId = "u1", bindings = {@SofaServiceBinding(bindingType = "bolt", serializeType = "json")})`, "implements Svc"), nil, DeclaredFormatOtherIdentity, ""},
		{"json and omitted conflict", impl(`@SofaService(interfaceType = Svc.class, bindings = {@SofaServiceBinding(bindingType = "bolt", serializeType = "json")})`, "implements Svc"),
			map[string]string{"com/x/impl/Svc2Impl.java": "package com.x.impl;\nimport com.x.api.Svc;\n" + sofaImports +
				"@SofaService(interfaceType = Svc.class, bindings = {@SofaServiceBinding(bindingType = \"bolt\")})\npublic class Svc2Impl implements Svc {}\n"},
			DeclaredFormatConflict, ""},
		{"factory method", "package com.x.impl;\nimport com.x.api.Svc;\n" + sofaImports +
			"public class Config {\n  @Bean @SofaService(interfaceType = Svc.class, bindings = {@SofaServiceBinding(bindingType = \"bolt\", serializeType = \"json\")})\n  public Svc svc() { return null; }\n}\n",
			nil, DeclaredFormatUnresolved, ""},
		{"abstract class", impl(`@SofaService(interfaceType = Svc.class, bindings = {@SofaServiceBinding(bindingType = "bolt", serializeType = "json")})`, "implements Svc"),
			nil, DeclaredFormatDeclared, FormatJSON},
		{"foreign SofaService annotation", "package com.x.impl;\nimport com.x.api.Svc;\nimport other.SofaService;\n" +
			"@SofaService(interfaceType = Svc.class)\npublic class SvcImpl implements Svc {}\n", nil, DeclaredFormatNone, ""},
		{"void interfaceType", impl(`@SofaService(interfaceType = void.class, bindings = {@SofaServiceBinding(bindingType = "bolt", serializeType = "json")})`, "implements Svc"), nil, DeclaredFormatDeclared, FormatJSON},
		{"constant interfaceType", impl(`@SofaService(interfaceType = Consts.SVC, bindings = {@SofaServiceBinding(bindingType = "bolt", serializeType = "json")})`, "implements Svc"), nil, DeclaredFormatNone, ""},
		{"constant uniqueId with interfaceType", impl(`@SofaService(interfaceType = Svc.class, uniqueId = Consts.UID, bindings = {@SofaServiceBinding(bindingType = "bolt", serializeType = "json")})`, "implements Svc"), nil, DeclaredFormatUnresolved, ""},
		{"constant uniqueId omitted interface", impl(`@SofaService(uniqueId = Consts.UID, bindings = {@SofaServiceBinding(bindingType = "bolt", serializeType = "json")})`, "implements Svc"), nil, DeclaredFormatUnresolved, ""},
		{"constant bindings omitted interface", impl(`@SofaService(bindings = Consts.BINDINGS)`, "implements Svc"), nil, DeclaredFormatUnresolved, ""},
		{"unparsed nested binding", impl(`@SofaService(interfaceType = Svc.class, bindings = {@SofaServiceBinding(bindingType = "bolt", serializeType = {1, @})})`, "implements Svc"), nil, DeclaredFormatUnresolved, ""},
		{"unreadable arguments omitted interface", impl(`@SofaService(bindings = {@SofaServiceBinding(bindingType = "bolt", serializeType = "json")}, x = {1, @})`, "implements Svc"), nil, DeclaredFormatUnresolved, ""},
		{"wildcard sofa import", "package com.x.impl;\nimport com.x.api.Svc;\nimport com.alipay.sofa.runtime.api.annotation.*;\n" +
			"@SofaService(interfaceType = Svc.class, bindings = {@SofaServiceBinding(bindingType = \"bolt\", serializeType = \"json\")})\npublic class SvcImpl implements Svc {}\n",
			nil, DeclaredFormatDeclared, FormatJSON},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			files := map[string]string{
				"com/x/api/Svc.java":      facade,
				"com/x/api/Other.java":    other,
				"com/x/impl/SvcImpl.java": tc.impl,
			}
			if tc.name == "factory method" {
				delete(files, "com/x/impl/SvcImpl.java")
				files["com/x/impl/Config.java"] = tc.impl
			}
			for k, v := range tc.extra {
				files[k] = v
			}
			idx := buildPublishIndex(t, files)
			got := SelectDeclaredFormat(idx, "com.x.api.Svc")
			if got.Status != tc.wantStatus || got.Format != tc.wantFormat {
				t.Fatalf("status/format = %s/%s, want %s/%s (decls=%+v reason=%q)", got.Status, got.Format, tc.wantStatus, tc.wantFormat, idx.Declarations, got.Reason)
			}
			if got.Status != DeclaredFormatNone && len(got.Declarations) == 0 {
				t.Errorf("declarations missing: %+v", got)
			}
		})
	}
}

func TestSelectDeclaredFormatAbstractClassIsUnresolved(t *testing.T) {
	idx := buildPublishIndex(t, map[string]string{
		"com/x/api/Svc.java": "package com.x.api;\npublic interface Svc { String a(); }\n",
		"com/x/impl/Base.java": "package com.x.impl;\nimport com.x.api.Svc;\n" + sofaImports +
			"@SofaService(interfaceType = Svc.class, bindings = {@SofaServiceBinding(bindingType = \"bolt\", serializeType = \"json\")})\npublic abstract class Base implements Svc {}\n",
	})
	got := SelectDeclaredFormat(idx, "com.x.api.Svc")
	if got.Status != DeclaredFormatUnresolved || len(idx.Declarations) != 1 || idx.Declarations[0].Unresolved != UnresolvedAbstractClass {
		t.Fatalf("got %+v decls=%+v", got, idx.Declarations)
	}
}

func TestSelectDeclaredFormatReportsRelativeLocation(t *testing.T) {
	idx := buildPublishIndex(t, map[string]string{
		"com/x/api/Svc.java": "package com.x.api;\npublic interface Svc { String a(); }\n",
		"com/x/impl/SvcImpl.java": "package com.x.impl;\nimport com.x.api.Svc;\n" + sofaImports + "\n" +
			"@SofaService(interfaceType = Svc.class, bindings = {@SofaServiceBinding(bindingType = \"bolt\", serializeType = \"json\")})\npublic class SvcImpl implements Svc {}\n",
	})
	got := SelectDeclaredFormat(idx, "com.x.api.Svc")
	want := []DeclarationRef{{
		File: "src/main/java/com/x/impl/SvcImpl.java", Line: 6, Implementation: "com.x.impl.SvcImpl",
		BindingType: "bolt", SerializeType: "json",
	}}
	if !reflect.DeepEqual(got.Declarations, want) {
		t.Fatalf("declarations = %+v, want %+v", got.Declarations, want)
	}
}

func TestPublishTraitsAndDuplicates(t *testing.T) {
	idx := buildPublishIndex(t, map[string]string{
		"com/x/dto/Req.java": `package com.x.dto;
import com.fasterxml.jackson.annotation.JsonProperty;
import lombok.Data;
@Data
public class Req extends Base {
  private static final long serialVersionUID = 1L;
  @JsonProperty("n") private String name;
  private Long id;
  public void setExtra(java.util.Map<String, Object> extra) {}
  public static void setGlobal(String g) {}
}
`,
		"com/x/dto/Base.java": `package com.x.dto;
import com.fasterxml.jackson.annotation.*;
@JsonIgnoreProperties(ignoreUnknown = true)
public abstract class Base {}
`,
		"com/x/a/Dup.java": "package com.x.dup;\npublic class Dup { private String a; }\n",
		"com/x/b/Dup.java": "package com.x.dup;\npublic class Dup { private Object a; }\n",
	})
	req := typeTraits(t, idx, "com.x.dto.Req")
	if req.Abstract {
		t.Errorf("Req abstract = true")
	}
	wantAnns := []string{"com.fasterxml.jackson.annotation.JsonProperty", "lombok.Data"}
	if !reflect.DeepEqual(req.Annotations, wantAnns) {
		t.Errorf("Req annotations = %v, want %v", req.Annotations, wantAnns)
	}
	wantSetters := []Field{{Name: "extra", Type: "java.util.Map<String, Object>"}}
	if !reflect.DeepEqual(req.Setters, wantSetters) {
		t.Errorf("Req setters = %+v, want %+v", req.Setters, wantSetters)
	}
	base := typeTraits(t, idx, "com.x.dto.Base")
	if !base.Abstract || !reflect.DeepEqual(base.Annotations, []string{"com.fasterxml.jackson.annotation.JsonIgnoreProperties"}) {
		t.Errorf("Base traits = %+v", base)
	}
	if files := idx.DuplicateTypes["com.x.dup.Dup"]; len(files) != 2 {
		t.Errorf("duplicate Dup files = %v", files)
	}
	if _, dup := idx.DuplicateTypes["com.x.dto.Req"]; dup {
		t.Errorf("Req flagged duplicate")
	}
}

func TestDescribeShowsPublishDeclaration(t *testing.T) {
	idx := buildPublishIndex(t, map[string]string{
		"com/x/api/Svc.java":   "package com.x.api;\npublic interface Svc { String a(); }\n",
		"com/x/api/Plain.java": "package com.x.api;\npublic interface Plain { String a(); }\n",
		"com/x/impl/SvcImpl.java": "package com.x.impl;\nimport com.x.api.Svc;\n" + sofaImports +
			"@SofaService(interfaceType = Svc.class, bindings = {@SofaServiceBinding(bindingType = \"bolt\", serializeType = \"json\")})\npublic class SvcImpl implements Svc {}\n",
	})
	desc, err := Describe(idx, "com.x.api.Svc", "")
	if err != nil {
		t.Fatalf("Describe: %v", err)
	}
	if desc.Publish == nil || desc.Publish.Status != DeclaredFormatDeclared || desc.Publish.Format != FormatJSON || len(desc.Publish.Declarations) != 1 {
		t.Fatalf("publish = %+v", desc.Publish)
	}
	plain, err := Describe(idx, "com.x.api.Plain", "")
	if err != nil {
		t.Fatalf("Describe plain: %v", err)
	}
	if plain.Publish != nil {
		t.Errorf("plain publish = %+v", plain.Publish)
	}
}

func typeTraits(t *testing.T, idx *Index, fqn string) TypeTraits {
	t.Helper()
	typ, ok := idx.Types[fqn]
	if !ok || typ.Traits == nil {
		t.Fatalf("type %s has no traits: %+v", fqn, typ)
	}
	return *typ.Traits
}

func TestTraitsCoverAllMembers(t *testing.T) {
	idx := buildPublishIndex(t, map[string]string{
		"com/x/dto/Req.java": `package com.x.dto;
import com.fasterxml.jackson.annotation.JsonIgnore;
import com.fasterxml.jackson.annotation.JsonAnySetter;
import com.fasterxml.jackson.annotation.JsonCreator;
public class Req {
  private String name;
  private transient Object payload;
  private static transient Object cache;
  @JsonIgnore public String getName() { return name; }
  @JsonAnySetter public void put(String k, Object v) {}
  @JsonCreator public static Req of(@com.fasterxml.jackson.annotation.JsonProperty("n") String n) { return null; }
}
`,
		"com/x/dto/Mode.java": `package com.x.dto;
import com.fasterxml.jackson.annotation.JsonProperty;
public enum Mode { @JsonProperty("on") ON, OFF }
`,
		"com/x/dto/Inj.java": `package com.x.dto;
import com.fasterxml.jackson.annotation.*;
import com.fasterxml.jackson.databind.annotation.*;
import lombok.*;
@Data
@EnumNaming(Object.class)
public class Inj { @JacksonInject private String a; @Override public String toString() { return ""; } }
`,
	})
	req := typeTraits(t, idx, "com.x.dto.Req")
	wantAnns := []string{
		"com.fasterxml.jackson.annotation.JsonAnySetter", "com.fasterxml.jackson.annotation.JsonCreator",
		"com.fasterxml.jackson.annotation.JsonIgnore", "com.fasterxml.jackson.annotation.JsonProperty",
	}
	if !reflect.DeepEqual(req.Annotations, wantAnns) {
		t.Errorf("Req annotations = %v, want %v", req.Annotations, wantAnns)
	}
	if want := []Field{{Name: "payload", Type: "Object"}}; !reflect.DeepEqual(req.Transient, want) {
		t.Errorf("Req transient = %+v, want %+v", req.Transient, want)
	}
	if mode := typeTraits(t, idx, "com.x.dto.Mode"); !reflect.DeepEqual(mode.Annotations, []string{"com.fasterxml.jackson.annotation.JsonProperty"}) {
		t.Errorf("Mode annotations = %v", mode.Annotations)
	}
	inj := typeTraits(t, idx, "com.x.dto.Inj")
	wantInj := []string{"Data", "Override", "com.fasterxml.jackson.annotation.EnumNaming", "com.fasterxml.jackson.annotation.JacksonInject"}
	if !reflect.DeepEqual(inj.Annotations, wantInj) {
		t.Errorf("Inj annotations = %v, want %v", inj.Annotations, wantInj)
	}
}

func TestNestedTraitsFollowTheirType(t *testing.T) {
	idx := buildPublishIndex(t, map[string]string{
		"com/x/nest/Holder.java": `package com.x.nest;
import com.fasterxml.jackson.annotation.JsonCreator;
public class Holder {
  public static class A { public static class Item { private String n; } }
  public static class B { public static class Item { private String n; @JsonCreator public Item(String n) {} } }
}
`,
	})
	a := typeTraits(t, idx, "com.x.nest.Holder.A.Item")
	b := typeTraits(t, idx, "com.x.nest.Holder.B.Item")
	if len(a.Annotations) != 0 || !reflect.DeepEqual(b.Annotations, []string{"com.fasterxml.jackson.annotation.JsonCreator"}) {
		t.Fatalf("A.Item %v, B.Item %v", a.Annotations, b.Annotations)
	}
	alias := idx.Types["com.x.nest.Item"]
	if alias.Traits != idx.Types["com.x.nest.Holder.A.Item"].Traits {
		t.Errorf("alias entry does not share the traits of the type it names")
	}
}

func TestIndexRecordsPartialSourcesAndMethodInterfaces(t *testing.T) {
	idx := buildPublishIndex(t, map[string]string{
		"com/x/api/Child.java":     "package com.x.api;\npublic interface Child extends Parent { String find(Long id); }\ninterface Parent { String find(String s); }\n",
		"com/x/api/Marker.java":    "package com.x.api;\npublic interface Marker {}\n",
		"com/x/api/Holder.java":    "package com.x.api;\npublic class Holder { public interface Inner { String a(); } }\n",
		"com/x/svc.javaapi/P.java": "package com.x.api;\npublic interface P { String good(Long id); Outer<String>.Inner<Integer> good(String s); }\n",
	})
	for _, iface := range []string{"com.x.api.Child", "com.x.api.Marker", "com.x.api.Inner"} {
		if !idx.MethodInterfaces[iface] {
			t.Errorf("%s not recorded as method interface: %v", iface, idx.MethodInterfaces)
		}
	}
	if idx.MethodInterfaces["com.x.api.Parent"] {
		t.Errorf("second interface in a file recorded as method interface")
	}
	if len(idx.PartialSources) != 1 {
		t.Fatalf("partial sources = %v", idx.PartialSources)
	}
	for path := range idx.PartialSources {
		if !strings.HasSuffix(path, filepath.Join("svc.javaapi", "P.java")) {
			t.Errorf("partial source = %s", path)
		}
	}
}

func TestDescribeOmitsTraits(t *testing.T) {
	idx := buildPublishIndex(t, map[string]string{
		"com/x/api/Svc.java": "package com.x.api;\nimport com.x.dto.Req;\npublic interface Svc { String a(Req r); }\n",
		"com/x/dto/Req.java": "package com.x.dto;\npublic class Req { private String a; public void setB(String b) {} }\n",
	})
	if idx.Types["com.x.dto.Req"].Traits == nil {
		t.Fatalf("index lost traits")
	}
	desc, err := Describe(idx, "com.x.api.Svc", "")
	if err != nil {
		t.Fatalf("Describe: %v", err)
	}
	req, ok := desc.Types["com.x.dto.Req"]
	if !ok || req.Traits != nil {
		t.Errorf("described Req = %+v", req)
	}
}
