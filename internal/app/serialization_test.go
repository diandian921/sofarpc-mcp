package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/diandian921/sofarpc-mcp/internal/appconfig"
	"github.com/diandian921/sofarpc-mcp/internal/schema"
)

func writeSource(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, body := range files {
		path := filepath.Join(root, "src/main/java", rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func publishImpl(iface, format string) string {
	return "package com.x.impl;\n" +
		"import com.alipay.sofa.runtime.api.annotation.SofaService;\n" +
		"import com.alipay.sofa.runtime.api.annotation.SofaServiceBinding;\n" +
		"import com.x.api." + iface + ";\n" +
		"@SofaService(interfaceType = " + iface + ".class, bindings = {@SofaServiceBinding(bindingType = \"bolt\", serializeType = \"" + format + "\")})\n" +
		"public class " + iface + "Impl implements " + iface + " {}\n"
}

func serializationWorkspace(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("SOFARPC_HOME", t.TempDir())
	writeSource(t, root, map[string]string{
		"com/x/api/FileSvc.java": `package com.x.api;
import java.util.List;
import java.util.Map;
import java.io.Serializable;
import com.x.dto.*;
public interface FileSvc {
  Result<List<FileDTO>> getFiles(List<Long> fileIds);
  Result<FileDTO> upload(Req req);
  String ov(String a);
  String ov(Integer a);
  void fire(String a);
  String anyObj(Object o);
  String ser(Serializable s);
  String rawList(List ids);
  String wild(List<? extends Number> ids);
  <T> T gen(T t);
  String page(Page<Item> p);
  String mapLong(Map<String, Long> m);
  String mapObj(Map<String, Object> m);
  String abs(AbsReq r);
  String extParent(ExtReq r);
  String node(Node n);
  String jsonProp(JReq r);
  String objField(ObjReq r);
  String setterObj(SetterReq r);
  String status(Status s);
  String none();
  String multi(Long id, String name);
  String getterIgnore(GetterReq r);
  String anySetter(AnyReq r);
  String creatorEnum(CreatorMode m);
  String constantEnum(ConstMode m);
  String transientObj(TransReq r);
  String inject(InjectReq r);
  String neutral(NeutralReq r);
  String dup(DupReq r);
  String chain(Chain<Long> c);
  String enumKey(Map<Status, Long> m);
  String nested(com.x.nest.Holder.B.Item i);
  String renamedGetter(RenGetReq r);
  String creatorKey(Map<CreatorMode, Long> m);
  String sameNameParent(com.x.nest.Pair.B.Entry e);
  String shadowedParam(RawS r);
  String price(java.math.BigDecimal amount);
  String amounts(List<java.math.BigDecimal> xs, Map<String, java.math.BigDecimal> m, java.math.BigDecimal[] arr);
  String pageAmounts(Page<java.math.BigDecimal> p);
  String setterRate(SetDec r);
}
`,
		"com/x/dto/SetDec.java":       "package com.x.dto;\npublic class SetDec { private String a; private String rate; public void setRate(java.math.BigDecimal r) {} }\n",
		"com/x/dto/Result.java":       "package com.x.dto;\npublic class Result<T> { private int code; private T data; }\n",
		"com/x/dto/FileDTO.java":      "package com.x.dto;\nimport java.net.URL;\npublic class FileDTO { private Long fileId; private URL requestUrl; }\n",
		"com/x/dto/Req.java":          "package com.x.dto;\nimport lombok.Data;\nimport java.util.List;\n@Data\npublic class Req extends BaseReq { private String name; private byte[] bytes; private List<Item> items; private Status status; }\n",
		"com/x/dto/BaseReq.java":      "package com.x.dto;\nimport java.util.Date;\npublic class BaseReq { private Date createdAt; private java.math.BigDecimal amount; }\n",
		"com/x/dto/Item.java":         "package com.x.dto;\npublic class Item { private Long id; }\n",
		"com/x/dto/Status.java":       "package com.x.dto;\npublic enum Status { ON, OFF }\n",
		"com/x/dto/Page.java":         "package com.x.dto;\nimport java.util.List;\npublic class Page<T> { private List<T> rows; private int total; }\n",
		"com/x/dto/AbsReq.java":       "package com.x.dto;\npublic abstract class AbsReq { private String a; }\n",
		"com/x/dto/ExtReq.java":       "package com.x.dto;\nimport com.ext.AbstractObject;\npublic class ExtReq extends AbstractObject { private String a; }\n",
		"com/x/dto/Node.java":         "package com.x.dto;\nimport java.util.List;\npublic class Node { private String name; private List<Node> children; }\n",
		"com/x/dto/JReq.java":         "package com.x.dto;\nimport com.fasterxml.jackson.annotation.JsonProperty;\npublic class JReq { @JsonProperty(\"n\") private String name; }\n",
		"com/x/dto/ObjReq.java":       "package com.x.dto;\npublic class ObjReq { private Object payload; }\n",
		"com/x/dto/SetterReq.java":    "package com.x.dto;\npublic class SetterReq { private String a; public void setExtra(Object v) {} }\n",
		"com/x/dto/GetterReq.java":    "package com.x.dto;\nimport com.fasterxml.jackson.annotation.JsonIgnore;\npublic class GetterReq { private String name; @JsonIgnore public String getName() { return name; } }\n",
		"com/x/dto/AnyReq.java":       "package com.x.dto;\nimport com.fasterxml.jackson.annotation.JsonAnySetter;\npublic class AnyReq { private String name; @JsonAnySetter public void put(String k, Object v) {} }\n",
		"com/x/dto/CreatorMode.java":  "package com.x.dto;\nimport com.fasterxml.jackson.annotation.JsonCreator;\npublic enum CreatorMode { ON; @JsonCreator public static CreatorMode of(String v) { return null; } }\n",
		"com/x/dto/ConstMode.java":    "package com.x.dto;\nimport com.fasterxml.jackson.annotation.JsonProperty;\npublic enum ConstMode { @JsonProperty(\"on\") ON }\n",
		"com/x/dto/TransReq.java":     "package com.x.dto;\nimport lombok.Data;\n@Data\npublic class TransReq { private String a; private transient Object payload; }\n",
		"com/x/dto/InjectReq.java":    "package com.x.dto;\nimport com.fasterxml.jackson.annotation.*;\npublic class InjectReq { @JacksonInject private String a; }\n",
		"com/x/dto/NeutralReq.java":   "package com.x.dto;\nimport com.fasterxml.jackson.annotation.*;\nimport com.fasterxml.jackson.databind.annotation.*;\n@JsonInclude(JsonInclude.Include.NON_NULL)\npublic class NeutralReq { @JsonSerialize(using = X.class) private String a; }\n",
		"com/x/dto/DupReq.java":       "package com.x.dto;\npublic class DupReq { private String a; }\n",
		"com/x/dto2/DupReq.java":      "package com.x.dto;\npublic class DupReq { private String a; }\n",
		"com/x/dto/Chain.java":        "package com.x.dto;\nimport java.util.List;\npublic class Chain<T> { private T v; private Chain<List<T>> next; }\n",
		"com/x/nest/Holder.java":      "package com.x.nest;\nimport com.fasterxml.jackson.annotation.JsonCreator;\npublic class Holder {\n  public static class A { public static class Item { private String n; } }\n  public static class B { public static class Item { private String n; @JsonCreator public Item(String n) {} } }\n}\n",
		"com/x/nest/Pair.java":        "package com.x.nest;\npublic class Pair {\n  public static class A { public static class Entry { private Object payload; } }\n  public static class B { public static class Entry extends com.x.nest.Pair.A.Entry { private String n; } }\n}\n",
		"com/x/dto/RenGetReq.java":    "package com.x.dto;\nimport com.fasterxml.jackson.annotation.JsonGetter;\npublic class RenGetReq { private String name; @JsonGetter(\"n\") public String getName() { return name; } public void setName(String v) {} }\n",
		"com/x/dto/BaseS.java":        "package com.x.dto;\npublic class BaseS<Long> { private Long v; }\n",
		"com/x/dto/RawS.java":         "package com.x.dto;\npublic class RawS extends BaseS { private String a; }\n",
		"com/x/impl/FileSvcImpl.java": publishImpl("FileSvc", "json"),

		"com/x/api/Parent.java":          "package com.x.api;\npublic interface Parent<T> { String save(T t); }\n",
		"com/x/api/ChildSvc.java":        "package com.x.api;\npublic interface ChildSvc extends Parent<Long> { String own(Long id); }\n",
		"com/x/impl/ChildSvcImpl.java":   publishImpl("ChildSvc", "json"),
		"com/x/api/Finder.java":          "package com.x.api;\npublic interface Finder { String find(String s); }\n",
		"com/x/api/OverSvc.java":         "package com.x.api;\npublic interface OverSvc extends Finder { String find(Long id); String solo(Long id); }\n",
		"com/x/impl/OverSvcImpl.java":    publishImpl("OverSvc", "json"),
		"com/x/api/LostSvc.java":         "package com.x.api;\nimport com.ext.RemoteBase;\npublic interface LostSvc extends RemoteBase { String a(Long id); }\n",
		"com/x/impl/LostSvcImpl.java":    publishImpl("LostSvc", "json"),
		"com/x/api/GenSvc.java":          "package com.x.api;\npublic interface GenSvc<T> { String a(Long id); }\n",
		"com/x/impl/GenSvcImpl.java":     publishImpl("GenSvc", "json"),
		"com/x/api/HesSvc.java":          "package com.x.api;\npublic interface HesSvc { String a(Long id); }\n",
		"com/x/impl/HesSvcImpl.java":     publishImpl("HesSvc", "hessian"),
		"com/x/api/ProtoSvc.java":        "package com.x.api;\npublic interface ProtoSvc { String a(Long id); }\n",
		"com/x/impl/ProtoSvcImpl.java":   publishImpl("ProtoSvc", "protobuf"),
		"com/x/api/PlainSvc.java":        "package com.x.api;\npublic interface PlainSvc { String a(Long id); }\n",
		"com/x/api/TwinSvc.java":         "package com.x.api;\npublic interface TwinSvc extends TwinBase { String find(Long id); }\ninterface TwinBase { String find(String s); }\n",
		"com/x/impl/TwinSvcImpl.java":    publishImpl("TwinSvc", "json"),
		"com/x/svc.javaapi/PartSvc.java": "package com.x.api;\npublic interface PartSvc { String good(Long id); Outer<String>.Inner<Integer> good(String s); }\n",
		"com/x/impl/PartSvcImpl.java":    publishImpl("PartSvc", "json"),
	})
	return root
}

func serializationService(root string) *Service {
	return New(fakeStore{cfg: appconfig.Config{
		Projects: map[string]appconfig.Project{"p": {WorkspaceRoot: root}},
		Servers: map[string]appconfig.Server{"p-test": {
			Address: "127.0.0.1:12200", Project: "p", Protocol: "bolt", TimeoutMS: 5000, AppName: "test",
		}},
	}})
}

func warningCodes(ws []PlanWarning) []string {
	var out []string
	for _, w := range ws {
		out = append(out, w.Code)
	}
	return out
}

func TestPlanSerializationFollowsDeclarationAndAdmission(t *testing.T) {
	root := serializationWorkspace(t)
	svc := serializationService(root)
	num := func(s string) json.Number { return json.Number(s) }
	cases := []struct {
		name       string
		service    string
		method     string
		named      map[string]interface{}
		paramTypes []string
		ordered    []interface{}
		wantFormat string
		wantSource string
		wantWarn   string
		reason     string
		wantBody   string
	}{
		{name: "json list", service: "com.x.api.FileSvc", method: "getFiles", named: map[string]interface{}{"fileIds": []interface{}{num("101"), num("9007199254740993")}}, wantFormat: "json", wantSource: "declaration", wantWarn: WarnJSONScalarCoercion},
		{name: "json dto with lombok, enum, bytes, inherited fields", service: "com.x.api.FileSvc", method: "upload", named: map[string]interface{}{"req": map[string]interface{}{"name": "a"}}, wantFormat: "json", wantSource: "declaration", wantWarn: WarnJSONScalarCoercion, wantBody: `{"name":"a"}`},
		{name: "json whole dto", service: "com.x.api.FileSvc", method: "upload", named: map[string]interface{}{"name": "a", "status": "ON"}, wantFormat: "json", wantSource: "declaration", wantBody: `{"name":"a","status":"ON"}`},
		{name: "json generic dto with arguments", service: "com.x.api.FileSvc", method: "page", named: map[string]interface{}{"p": map[string]interface{}{}}, wantFormat: "json", wantSource: "declaration"},
		{name: "json self-recursive dto", service: "com.x.api.FileSvc", method: "node", named: map[string]interface{}{"n": map[string]interface{}{}}, wantFormat: "json", wantSource: "declaration"},
		{name: "json map string long", service: "com.x.api.FileSvc", method: "mapLong", named: map[string]interface{}{"m": map[string]interface{}{}}, wantFormat: "json", wantSource: "declaration"},
		{name: "json enum", service: "com.x.api.FileSvc", method: "status", named: map[string]interface{}{"s": "ON"}, wantFormat: "json", wantSource: "declaration"},
		{name: "json zero args", service: "com.x.api.FileSvc", method: "none", named: map[string]interface{}{}, wantFormat: "json", wantSource: "declaration"},
		{name: "json multi args", service: "com.x.api.FileSvc", method: "multi", named: map[string]interface{}{"name": "n", "id": num("1")}, wantFormat: "json", wantSource: "declaration", wantBody: `[1,"n"]`},
		{name: "json ordered args", service: "com.x.api.FileSvc", method: "multi", ordered: []interface{}{num("7"), "m"}, wantFormat: "json", wantSource: "declaration", wantBody: `[7,"m"]`},
		{name: "json single ordered arg", service: "com.x.api.OverSvc", method: "solo", ordered: []interface{}{num("9007199254740993")}, wantFormat: "json", wantSource: "declaration", wantBody: `9007199254740993`},
		{name: "json zero args body", service: "com.x.api.FileSvc", method: "none", ordered: []interface{}{}, wantFormat: "json", wantSource: "declaration", wantBody: `[]`},
		{name: "serialization-only jackson annotations", service: "com.x.api.FileSvc", method: "neutral", named: map[string]interface{}{"r": map[string]interface{}{}}, wantFormat: "json", wantSource: "declaration"},
		{name: "enum map key", service: "com.x.api.FileSvc", method: "enumKey", named: map[string]interface{}{"m": map[string]interface{}{}}, wantFormat: "json", wantSource: "declaration"},
		{name: "jackson annotation on getter", service: "com.x.api.FileSvc", method: "getterIgnore", named: map[string]interface{}{"r": map[string]interface{}{}}, wantFormat: "hessian2", wantWarn: WarnJSONNotAdmitted, reason: "JsonIgnore"},
		{name: "any setter", service: "com.x.api.FileSvc", method: "anySetter", named: map[string]interface{}{"r": map[string]interface{}{}}, wantFormat: "hessian2", wantWarn: WarnJSONNotAdmitted, reason: "JsonAnySetter"},
		{name: "enum with creator", service: "com.x.api.FileSvc", method: "creatorEnum", named: map[string]interface{}{"m": "ON"}, wantFormat: "hessian2", wantWarn: WarnJSONNotAdmitted, reason: "JsonCreator"},
		{name: "enum constant annotation", service: "com.x.api.FileSvc", method: "constantEnum", named: map[string]interface{}{"m": "ON"}, wantFormat: "hessian2", wantWarn: WarnJSONNotAdmitted, reason: "JsonProperty"},
		{name: "transient object property", service: "com.x.api.FileSvc", method: "transientObj", named: map[string]interface{}{"r": map[string]interface{}{}}, wantFormat: "hessian2", wantWarn: WarnJSONNotAdmitted, reason: "r.payload"},
		{name: "jackson inject via wildcard", service: "com.x.api.FileSvc", method: "inject", named: map[string]interface{}{"r": map[string]interface{}{}}, wantFormat: "hessian2", wantWarn: WarnJSONNotAdmitted, reason: "JacksonInject"},
		{name: "duplicate dto", service: "com.x.api.FileSvc", method: "dup", named: map[string]interface{}{"r": map[string]interface{}{}}, wantFormat: "hessian2", wantWarn: WarnJSONNotAdmitted, reason: "defined in 2 source files"},
		{name: "recursion with changing type arguments", service: "com.x.api.FileSvc", method: "chain", named: map[string]interface{}{"c": map[string]interface{}{}}, wantFormat: "hessian2", wantWarn: WarnJSONNotAdmitted, reason: "changing type arguments"},
		{name: "nested dto sharing a simple name", service: "com.x.api.FileSvc", method: "nested", named: map[string]interface{}{"i": map[string]interface{}{}}, wantFormat: "hessian2", wantWarn: WarnJSONNotAdmitted, reason: "JsonCreator"},
		{name: "bigdecimal param sent as string", service: "com.x.api.FileSvc", method: "price", named: map[string]interface{}{"amount": num("1234567890.12345678")}, wantFormat: "json", wantBody: `"1234567890.12345678"`},
		{name: "bigdecimal ordered arg sent as string", service: "com.x.api.FileSvc", method: "price", ordered: []interface{}{num("1e3")}, wantFormat: "json", wantBody: `"1e3"`},
		{name: "inherited bigdecimal field sent as string", service: "com.x.api.FileSvc", method: "upload", named: map[string]interface{}{"req": map[string]interface{}{"name": "a", "amount": num("1.50"), "bogus": num("1.5")}}, wantFormat: "json", wantBody: `{"amount":"1.50","bogus":1.5,"name":"a"}`},
		{name: "bigdecimal string and null kept", service: "com.x.api.FileSvc", method: "upload", named: map[string]interface{}{"req": map[string]interface{}{"amount": "9.99", "createdAt": nil}}, wantFormat: "json", wantBody: `{"amount":"9.99","createdAt":null}`},
		{name: "whole dto bigdecimal field", service: "com.x.api.FileSvc", method: "upload", named: map[string]interface{}{"name": "a", "amount": num("2.0")}, wantFormat: "json", wantBody: `{"amount":"2.0","name":"a"}`},
		{name: "bigdecimal elements, values and array items", service: "com.x.api.FileSvc", method: "amounts", ordered: []interface{}{[]interface{}{num("1.1")}, map[string]interface{}{"k": num("2.2")}, []interface{}{num("3.3")}}, wantFormat: "json", wantBody: `[["1.1"],{"k":"2.2"},["3.3"]]`},
		{name: "bigdecimal type argument of generic dto", service: "com.x.api.FileSvc", method: "pageAmounts", named: map[string]interface{}{"p": map[string]interface{}{"rows": []interface{}{num("1.25")}, "total": num("2")}}, wantFormat: "json", wantBody: `{"rows":["1.25"],"total":2}`},
		{name: "bigdecimal setter wins over field", service: "com.x.api.FileSvc", method: "setterRate", named: map[string]interface{}{"r": map[string]interface{}{"rate": num("0.1"), "a": "x"}}, wantFormat: "json", wantBody: `{"a":"x","rate":"0.1"}`},
		{name: "named json getter renames input", service: "com.x.api.FileSvc", method: "renamedGetter", named: map[string]interface{}{"r": map[string]interface{}{}}, wantFormat: "hessian2", wantWarn: WarnJSONNotAdmitted, reason: "JsonGetter"},
		{name: "enum map key with creator", service: "com.x.api.FileSvc", method: "creatorKey", named: map[string]interface{}{"m": map[string]interface{}{}}, wantFormat: "hessian2", wantWarn: WarnJSONNotAdmitted, reason: "JsonCreator"},
		{name: "parent nested class sharing a simple name", service: "com.x.api.FileSvc", method: "sameNameParent", named: map[string]interface{}{"e": map[string]interface{}{}}, wantFormat: "hessian2", wantWarn: WarnJSONNotAdmitted, reason: "e.payload"},
		{name: "type parameter named like a JDK type", service: "com.x.api.FileSvc", method: "shadowedParam", named: map[string]interface{}{"r": map[string]interface{}{}}, wantFormat: "hessian2", wantWarn: WarnJSONNotAdmitted, reason: "unbound type variable"},
		{name: "overload in second interface of a file", service: "com.x.api.TwinSvc", method: "find", paramTypes: []string{"java.lang.Long"}, ordered: []interface{}{num("1")}, wantFormat: "hessian2", wantWarn: WarnJSONNotAdmitted, reason: "not indexed"},
		{name: "partially parsed interface", service: "com.x.api.PartSvc", method: "good", paramTypes: []string{"java.lang.Long"}, ordered: []interface{}{num("1")}, wantFormat: "hessian2", wantWarn: WarnJSONNotAdmitted, reason: "partially parsed"},
		{name: "overload", service: "com.x.api.FileSvc", method: "ov", paramTypes: []string{"java.lang.String"}, ordered: []interface{}{"a"}, wantFormat: "hessian2", wantSource: "default", wantWarn: WarnJSONNotAdmitted, reason: "dispatches by method name"},
		{name: "void", service: "com.x.api.FileSvc", method: "fire", named: map[string]interface{}{"a": "x"}, wantFormat: "hessian2", wantSource: "default", wantWarn: WarnJSONNotAdmitted, reason: "returns void"},
		{name: "object param", service: "com.x.api.FileSvc", method: "anyObj", named: map[string]interface{}{"o": "x"}, wantFormat: "hessian2", wantWarn: WarnJSONNotAdmitted, reason: "java.lang.Object"},
		{name: "serializable param", service: "com.x.api.FileSvc", method: "ser", named: map[string]interface{}{"s": "x"}, wantFormat: "hessian2", wantWarn: WarnJSONNotAdmitted, reason: "java.io.Serializable"},
		{name: "raw list", service: "com.x.api.FileSvc", method: "rawList", named: map[string]interface{}{"ids": []interface{}{}}, wantFormat: "hessian2", wantWarn: WarnJSONNotAdmitted, reason: "raw java.util.List"},
		{name: "wildcard", service: "com.x.api.FileSvc", method: "wild", named: map[string]interface{}{"ids": []interface{}{}}, wantFormat: "hessian2", wantWarn: WarnJSONNotAdmitted, reason: "wildcard"},
		{name: "method type variable", service: "com.x.api.FileSvc", method: "gen", named: map[string]interface{}{"t": "x"}, wantFormat: "hessian2", wantWarn: WarnJSONNotAdmitted, reason: "not determinable"},
		{name: "map with object values", service: "com.x.api.FileSvc", method: "mapObj", named: map[string]interface{}{"m": map[string]interface{}{}}, wantFormat: "hessian2", wantWarn: WarnJSONNotAdmitted, reason: "m{}"},
		{name: "abstract dto", service: "com.x.api.FileSvc", method: "abs", named: map[string]interface{}{"r": map[string]interface{}{}}, wantFormat: "hessian2", wantWarn: WarnJSONNotAdmitted, reason: "abstract"},
		{name: "dto parent without source", service: "com.x.api.FileSvc", method: "extParent", named: map[string]interface{}{"r": map[string]interface{}{}}, wantFormat: "hessian2", wantWarn: WarnJSONNotAdmitted, reason: "parent class AbstractObject"},
		{name: "jackson rename", service: "com.x.api.FileSvc", method: "jsonProp", named: map[string]interface{}{"r": map[string]interface{}{}}, wantFormat: "hessian2", wantWarn: WarnJSONNotAdmitted, reason: "JsonProperty"},
		{name: "object field", service: "com.x.api.FileSvc", method: "objField", named: map[string]interface{}{"r": map[string]interface{}{}}, wantFormat: "hessian2", wantWarn: WarnJSONNotAdmitted, reason: "r.payload"},
		{name: "setter-only object property", service: "com.x.api.FileSvc", method: "setterObj", named: map[string]interface{}{"r": map[string]interface{}{}}, wantFormat: "hessian2", wantWarn: WarnJSONNotAdmitted, reason: "r.extra"},
		{name: "inherited type variable", service: "com.x.api.ChildSvc", method: "save", paramTypes: []string{"java.lang.Object"}, ordered: []interface{}{num("1")}, wantFormat: "hessian2", wantWarn: WarnJSONNotAdmitted, reason: "type variable"},
		{name: "child own method", service: "com.x.api.ChildSvc", method: "own", named: map[string]interface{}{"id": num("1")}, wantFormat: "json", wantSource: "declaration"},
		{name: "overload across parent", service: "com.x.api.OverSvc", method: "find", paramTypes: []string{"java.lang.Long"}, ordered: []interface{}{num("1")}, wantFormat: "hessian2", wantWarn: WarnJSONNotAdmitted, reason: "2 declarations"},
		{name: "unique method with parent", service: "com.x.api.OverSvc", method: "solo", named: map[string]interface{}{"id": num("1")}, wantFormat: "json", wantSource: "declaration"},
		{name: "parent interface without source", service: "com.x.api.LostSvc", method: "a", named: map[string]interface{}{"id": num("1")}, wantFormat: "hessian2", wantWarn: WarnJSONNotAdmitted, reason: "RemoteBase"},
		{name: "generic service interface", service: "com.x.api.GenSvc", method: "a", named: map[string]interface{}{"id": num("1")}, wantFormat: "hessian2", wantWarn: WarnJSONNotAdmitted, reason: "generic"},
		{name: "exact paramTypes mismatch", service: "com.x.api.FileSvc", method: "multi", paramTypes: []string{"java.lang.String", "java.lang.String"}, ordered: []interface{}{"1", "n"}, wantFormat: "hessian2", wantWarn: WarnJSONNotAdmitted, reason: "do not match"},
		{name: "declared hessian alias", service: "com.x.api.HesSvc", method: "a", named: map[string]interface{}{"id": num("1")}, wantFormat: "hessian2", wantSource: "declaration"},
		{name: "unsupported declaration", service: "com.x.api.ProtoSvc", method: "a", named: map[string]interface{}{"id": num("1")}, wantFormat: "hessian2", wantSource: "default", wantWarn: WarnDeclarationNotUsed, reason: "protobuf"},
		{name: "no declaration", service: "com.x.api.PlainSvc", method: "a", named: map[string]interface{}{"id": num("1")}, wantFormat: "hessian2", wantSource: "default"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			input := InvocationInput{Server: "p-test", Service: tc.service, Method: tc.method, ParamTypes: tc.paramTypes}
			if tc.ordered != nil {
				input.OrderedArguments = tc.ordered
				input.HasOrderedArguments = true
			} else {
				input.NamedArguments = tc.named
			}
			plan, err := svc.PlanInvocation(context.Background(), input)
			if err != nil {
				t.Fatalf("PlanInvocation: %v", err)
			}
			got := plan.Serialization
			if got.Format != tc.wantFormat {
				t.Fatalf("format = %s, want %s (warnings %+v)", got.Format, tc.wantFormat, got.Warnings)
			}
			if tc.wantSource != "" && got.Source != tc.wantSource {
				t.Errorf("source = %s, want %s", got.Source, tc.wantSource)
			}
			codes := warningCodes(got.Warnings)
			if tc.wantWarn == "" && got.Format == "hessian2" && len(codes) != 0 {
				t.Errorf("unexpected warnings %v", codes)
			}
			if tc.wantWarn != "" {
				if len(codes) == 0 || codes[0] != tc.wantWarn {
					t.Fatalf("warnings = %v, want %s", codes, tc.wantWarn)
				}
				if tc.reason != "" && !strings.Contains(got.Warnings[0].Message, tc.reason) {
					t.Errorf("warning message %q lacks %q", got.Warnings[0].Message, tc.reason)
				}
				if !reflect.DeepEqual(warningCodes(plan.Warnings)[len(plan.Warnings)-len(codes):], codes) {
					t.Errorf("plan warnings %v do not carry serialization warnings %v", warningCodes(plan.Warnings), codes)
				}
			}
			if got.Format == "json" && len(plan.JSONArguments) != len(plan.Method.ParamTypes) {
				t.Errorf("json args %v do not match param types %v", plan.JSONArguments, plan.Method.ParamTypes)
			}
			if tc.wantBody != "" {
				if body := plan.Display()["jsonBody"]; body != tc.wantBody {
					t.Errorf("jsonBody = %v, want %s", body, tc.wantBody)
				}
			}
			if got.Format == "hessian2" && plan.JSONArguments != nil {
				t.Errorf("hessian plan carries JSON args %v", plan.JSONArguments)
			}
		})
	}
}

func TestPlanJSONPreviewShowsBodyAndDeclaration(t *testing.T) {
	root := serializationWorkspace(t)
	plan, err := serializationService(root).PlanInvocation(context.Background(), InvocationInput{
		Server: "p-test", Service: "com.x.api.FileSvc", Method: "getFiles",
		NamedArguments: map[string]interface{}{"fileIds": []interface{}{json.Number("9007199254740993")}},
	})
	if err != nil {
		t.Fatalf("PlanInvocation: %v", err)
	}
	display := plan.Display()
	if display["serializeType"] != "json" || display["serializeTypeSource"] != "declaration" {
		t.Errorf("display serialization = %v / %v", display["serializeType"], display["serializeTypeSource"])
	}
	if display["jsonBody"] != "[9007199254740993]" {
		t.Errorf("jsonBody = %v", display["jsonBody"])
	}
	decl := plan.Serialization.Declaration
	if decl == nil || len(decl.Declarations) != 1 || decl.Declarations[0].File != "src/main/java/com/x/impl/FileSvcImpl.java" || decl.Declarations[0].Line != 5 {
		t.Errorf("declaration = %+v", decl)
	}
}

func TestPlanExplicitAddressStaysHessian(t *testing.T) {
	plan, err := New(fakeStore{}).PlanInvocation(context.Background(), InvocationInput{
		Address: "127.0.0.1:1", Service: "com.x.api.FileSvc", Method: "getFiles",
		ParamTypes: []string{"java.util.List"}, OrderedArguments: []interface{}{[]interface{}{}}, HasOrderedArguments: true,
	})
	if err != nil {
		t.Fatalf("PlanInvocation: %v", err)
	}
	if plan.Serialization.Format != "hessian2" || plan.Serialization.Source != SerializationSourceDefault || len(plan.Serialization.Warnings) != 0 {
		t.Errorf("serialization = %+v", plan.Serialization)
	}
}

type countingSource struct {
	loads int
}

func (c *countingSource) Load(ctx context.Context, projectName string, project appconfig.Project) (*schema.Index, error) {
	c.loads++
	return LocalSourceIndex{}.Load(ctx, projectName, project)
}

func TestPlanLoadsSourceIndexOnce(t *testing.T) {
	root := serializationWorkspace(t)
	inputs := map[string]InvocationInput{
		"named":     {Server: "p-test", Service: "com.x.api.FileSvc", Method: "multi", NamedArguments: map[string]interface{}{"id": json.Number("1"), "name": "n"}},
		"exact dto": {Server: "p-test", Service: "com.x.api.FileSvc", Method: "upload", ParamTypes: []string{"com.x.dto.Req"}, OrderedArguments: []interface{}{map[string]interface{}{}}, HasOrderedArguments: true},
		"exact jdk": {Server: "p-test", Service: "com.x.api.FileSvc", Method: "multi", ParamTypes: []string{"java.lang.Long", "java.lang.String"}, OrderedArguments: []interface{}{json.Number("1"), "n"}, HasOrderedArguments: true},
	}
	for name, input := range inputs {
		t.Run(name, func(t *testing.T) {
			src := &countingSource{}
			svc := serializationService(root)
			svc.Source = src
			if _, err := svc.PlanInvocation(context.Background(), input); err != nil {
				t.Fatalf("PlanInvocation: %v", err)
			}
			if src.loads != 1 {
				t.Errorf("source index loaded %d times, want 1", src.loads)
			}
		})
	}
}

func TestAdmissionRejectsTypeWithoutTraits(t *testing.T) {
	idx := &schema.Index{
		Types: map[string]schema.TypeSchema{
			"com.x.api.Svc": {Type: "com.x.api.Svc", Kind: "interface", SourceFile: "Svc.java"},
			"com.x.dto.Req": {Type: "com.x.dto.Req", Kind: "class", SourceFile: "Req.java", Fields: []schema.Field{{Name: "a", Type: "String"}}},
		},
		Methods: []schema.Method{{
			Service: "com.x.api.Svc", Method: "a", Package: "com.x.api", ReturnType: "String",
			Parameters: []schema.Parameter{{Name: "r", Type: "com.x.dto.Req"}},
		}},
		MethodInterfaces: map[string]bool{"com.x.api.Svc": true},
	}
	_, err := newJSONAdmission(idx).admit("com.x.api.Svc", "a", nil)
	if err == nil || !strings.Contains(err.Error(), "no admission facts") {
		t.Fatalf("admit = %v, want rejection for missing traits", err)
	}
	withTraits := idx.Types["com.x.dto.Req"]
	withTraits.Traits = &schema.TypeTraits{}
	idx.Types["com.x.dto.Req"] = withTraits
	if _, err := newJSONAdmission(idx).admit("com.x.api.Svc", "a", nil); err != nil {
		t.Fatalf("admit with traits = %v", err)
	}
}

func TestPlanJSONLeavesCallerInputUnchanged(t *testing.T) {
	root := serializationWorkspace(t)
	req := map[string]interface{}{"amount": json.Number("1.5"), "items": []interface{}{map[string]interface{}{"id": json.Number("7")}}}
	plan, err := serializationService(root).PlanInvocation(context.Background(), InvocationInput{
		Server: "p-test", Service: "com.x.api.FileSvc", Method: "upload",
		NamedArguments: map[string]interface{}{"req": req},
	})
	if err != nil {
		t.Fatalf("PlanInvocation: %v", err)
	}
	if body := plan.Display()["jsonBody"]; body != `{"amount":"1.5","items":[{"id":7}]}` {
		t.Fatalf("jsonBody = %v", body)
	}
	if _, ok := req["amount"].(json.Number); !ok {
		t.Errorf("caller input changed: amount = %#v", req["amount"])
	}
}
