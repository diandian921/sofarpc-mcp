package schema

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"github.com/diandian921/sofarpc-mcp/internal/javaparser"
)

type Project struct {
	Name            string
	WorkspaceRoot   string
	ServicePrefixes []string
}

type Method struct {
	Service     string            `json:"service"`
	Interface   string            `json:"interface"`
	Package     string            `json:"package"`
	Method      string            `json:"method"`
	ReturnType  string            `json:"returnType"`
	Parameters  []Parameter       `json:"parameters"`
	Summary     string            `json:"summary,omitempty"`
	SourceFile  string            `json:"sourceFile"`
	Score       int               `json:"score,omitempty"`
	Evidence    []string          `json:"evidence,omitempty"`
	OutOfPrefix bool              `json:"outOfPrefix,omitempty"`
	SourceHash  string            `json:"sourceHash,omitempty"`
	Imports     map[string]string `json:"imports,omitempty"`
	// TypeParams 是方法 declared type parameters 的简单名列表(`<T, K extends X>` → ["T", "K"])。
	// rpc_types.go 用它精确识别 type variable,避免把同名 same-pkg class 误判为 DTO(Plan B P3 fix)。
	TypeParams []string `json:"typeParams,omitempty"`
	// ExampleArguments 是一份 named 形态的参数占位骨架(结构正确、值是占位:String→"",
	// 数字→0),供 agent 复制后填真实值直接 invoke。它在 **Describe 时** 现算(依赖解析
	// 上下文),不进 schema cache —— 缓存里恒为 nil,故新增此字段无需 bump indexCacheVersion。
	ExampleArguments map[string]interface{} `json:"exampleArguments,omitempty"`
}

type Parameter struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

type TypeSchema struct {
	Type       string            `json:"type"`
	Kind       string            `json:"kind"`
	Fields     []Field           `json:"fields,omitempty"`
	EnumValues []string          `json:"enumValues,omitempty"`
	Unresolved bool              `json:"unresolved,omitempty"`
	SourceFile string            `json:"sourceFile,omitempty"`
	Imports    map[string]string `json:"imports,omitempty"`
	// Extends lists the direct supertype refs as written (a class has at most one;
	// kept as a slice for interfaces). Describe follows these to surface inherited
	// fields, which Hessian serializes. Empty for types with no superclass.
	Extends []string `json:"extends,omitempty"`
	// TypeParams 是 class declared type parameters 的简单名列表(`class Page<T, K>` → ["T", "K"])。
	// rpc_types.go 用它精确识别 type variable(Plan B P3 fix)。
	TypeParams []string `json:"typeParams,omitempty"`
	// Traits holds JSON-admission facts for classes, enums and records. A
	// nested type's alias entry shares it with the real-FQN entry. It is kept in
	// the index cache and left out of describe output.
	Traits *TypeTraits `json:"traits,omitempty"`
}

type Field struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

type Description struct {
	Service    string                 `json:"service"`
	Methods    []Method               `json:"methods"`
	Types      map[string]TypeSchema  `json:"types,omitempty"`
	Warnings   []string               `json:"warnings,omitempty"`
	SourceRoot string                 `json:"sourceRoot,omitempty"`
	Stats      map[string]interface{} `json:"stats,omitempty"`
	// Publish is what the local @SofaService declarations say about the
	// service's wire format; nil when no declaration names the service.
	Publish *DeclaredFormat `json:"publish,omitempty"`
}

type Index struct {
	Project     Project
	Methods     []Method
	Types       map[string]TypeSchema
	Warnings    []string
	SourceRoots []string
	// Declarations lists every @SofaService found in source, in source order.
	Declarations []PublishDeclaration `json:",omitempty"`
	// DuplicateTypes maps an FQN defined in more than one file to those files.
	DuplicateTypes map[string][]string `json:",omitempty"`
	// PartialSources holds source files the parser had to recover from; their
	// declarations may be incomplete.
	PartialSources map[string]bool `json:",omitempty"`
	// MethodInterfaces holds the interfaces whose methods are indexed. Each
	// source file contributes at most one, see indexedInterface; another
	// interface in the same file has a TypeSchema but no methods.
	MethodInterfaces map[string]bool `json:",omitempty"`
}

// BuildIndex 走 2 pass:
//
//	Pass 1: walk + parse 所有 .java 文件,收集全工程 type FQN 集合
//	Pass 2: in-memory 调 adapter,wildcard import 用 Pass 1 的集合展开
//
// 老的 1-pass parseJavaFile 在 Task 7 cutover 之后从 schema 包内部被 adapter 替换;
// 这里 BuildIndex 主循环已经走 javaparser + adapter 路径。
func BuildIndex(project Project) (*Index, error) {
	roots, err := DiscoverSourceRoots(project.WorkspaceRoot)
	if err != nil {
		return nil, err
	}
	idx := &Index{Project: project, Types: map[string]TypeSchema{}, SourceRoots: append([]string(nil), roots...)}

	parsed, topLevelFQNs, warnings, err := gatherCompilationUnits(roots)
	if err != nil {
		return nil, err
	}
	idx.Warnings = warnings

	definedIn := map[string]map[string]bool{}
	for _, p := range parsed {
		methods, types := adaptCompilationUnit(p.cu, p.path, p.body, project.ServicePrefixes, topLevelFQNs)
		idx.Methods = append(idx.Methods, methods...)
		for fqn, typ := range types {
			idx.Types[fqn] = typ
			if definedIn[fqn] == nil {
				definedIn[fqn] = map[string]bool{}
			}
			definedIn[fqn][p.path] = true
		}
		idx.Declarations = append(idx.Declarations, adaptPublishInfo(p.cu, p.path, topLevelFQNs)...)
		if len(p.cu.Warnings) > 0 {
			if idx.PartialSources == nil {
				idx.PartialSources = map[string]bool{}
			}
			idx.PartialSources[p.path] = true
		}
		if iface := indexedInterface(p.cu); iface != "" {
			if idx.MethodInterfaces == nil {
				idx.MethodInterfaces = map[string]bool{}
			}
			idx.MethodInterfaces[iface] = true
		}
	}
	idx.DuplicateTypes = duplicateDefinitions(definedIn)

	sort.Slice(idx.Methods, func(i, j int) bool {
		if idx.Methods[i].Service == idx.Methods[j].Service {
			return idx.Methods[i].Method < idx.Methods[j].Method
		}
		return idx.Methods[i].Service < idx.Methods[j].Service
	})
	return idx, nil
}

func duplicateDefinitions(definedIn map[string]map[string]bool) map[string][]string {
	var out map[string][]string
	for fqn, files := range definedIn {
		if len(files) < 2 {
			continue
		}
		if out == nil {
			out = map[string][]string{}
		}
		list := make([]string, 0, len(files))
		for f := range files {
			list = append(list, f)
		}
		sort.Strings(list)
		out[fqn] = list
	}
	return out
}

// parsedFile 把每个 .java 文件的解析结果跟原始 bytes 一起缓存,避免 Pass 2 再 parse 一遍。
//
// 内存 trade-off(codex review #2):假设 100 个 .java 文件 / 每个 10KB body + 30KB AST,
// 总 cache ≈ 4MB。 facade 工程典型规模(fundsalesmrksupport ~600 个 .java 文件,平均 6KB)
// 估算上限 ~25MB,可接受。 大型 monorepo(>5000 文件)真撞到再切 2-pass re-parse 模式。
type parsedFile struct {
	path string
	body []byte
	cu   *javaparser.CompilationUnit
}

// gatherCompilationUnits 是 BuildIndex 的 Pass 1。
// 遍历所有 source root 并 parse 每个 .java 文件。单文件读取/解析失败不阻断其余
// 文件，但会作为 warning 返回并最终通过 Index/Description 暴露给调用方。
//
// 收集顶层 type FQN 进 topLevelFQNs(用于 wildcard import 展开);nested 不在 topLevel。
func gatherCompilationUnits(roots []string) ([]parsedFile, map[string]bool, []string, error) {
	var parsed []parsedFile
	var warnings []string
	topLevelFQNs := map[string]bool{}
	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				warnings = append(warnings, fmt.Sprintf("skip %s: %v", path, err))
				return nil
			}
			if d.IsDir() {
				if shouldIgnoreDir(d.Name()) {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".java") {
				return nil
			}
			body, readErr := os.ReadFile(path)
			if readErr != nil {
				warnings = append(warnings, fmt.Sprintf("skip %s: %v", path, readErr))
				return nil
			}
			cu, parseErr := javaparser.Parse(body, path)
			if parseErr != nil || cu == nil {
				if parseErr == nil {
					parseErr = fmt.Errorf("parser returned no compilation unit")
				}
				warnings = append(warnings, fmt.Sprintf("skip %s: %v", path, parseErr))
				return nil
			}
			for _, warning := range cu.Warnings {
				warnings = append(warnings, fmt.Sprintf("recover %s at %d:%d: %s", path, warning.Pos.Line, warning.Pos.Col, warning.Message))
			}
			if cu.Package != nil {
				// dstAll = nil: BuildIndex 只需要 topLevel 给 wildcard 用,nested 已通过
				// 各文件 adapter 路径单独 emit 进 idx.Types
				collectTypeFQNs(cu.Package.Name, cu.Types, nil, topLevelFQNs)
			}
			parsed = append(parsed, parsedFile{path: path, body: body, cu: cu})
			return nil
		})
		if err != nil {
			return nil, nil, nil, err
		}
	}
	return parsed, topLevelFQNs, warnings, nil
}

// maxSourceRootDepth bounds how deep DiscoverSourceRoots walks below the
// workspace before giving up on a subtree, so a pathological tree cannot make
// discovery walk unboundedly.
const maxSourceRootDepth = 8

func DiscoverSourceRoots(workspace string) ([]string, error) {
	info, err := os.Stat(workspace)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", workspace)
	}
	seen := map[string]bool{}
	var roots []string
	err = filepath.WalkDir(workspace, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		if path != workspace && shouldIgnoreDir(d.Name()) {
			return filepath.SkipDir
		}
		rel, _ := filepath.Rel(workspace, path)
		if rel != "." && strings.Count(rel, string(os.PathSeparator)) > maxSourceRootDepth {
			return filepath.SkipDir
		}
		slashRel := filepath.ToSlash(rel)
		// Match a nested src/main/java, or the workspace itself being one (rel ".").
		slashWorkspace := filepath.ToSlash(strings.TrimRight(workspace, `/\`))
		if slashRel == "src/main/java" || strings.HasSuffix(slashRel, "/src/main/java") ||
			(rel == "." && (slashWorkspace == "src/main/java" || strings.HasSuffix(slashWorkspace, "/src/main/java"))) {
			if !seen[path] {
				seen[path] = true
				roots = append(roots, path)
			}
			return filepath.SkipDir
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(roots)
	return roots, nil
}

func Describe(idx *Index, service string, methodFilter string) (Description, error) {
	desc := Description{
		Service: service, Types: map[string]TypeSchema{}, Stats: map[string]interface{}{},
		Warnings: append([]string(nil), idx.Warnings...), SourceRoot: idx.Project.WorkspaceRoot,
	}
	serviceFound := false
	for _, method := range idx.Methods {
		if method.Service != service {
			continue
		}
		serviceFound = true
		if methodFilter != "" && method.Method != methodFilter {
			continue
		}
		// Fill the example-argument skeleton on the returned copy (not the cached
		// Index.Method): it needs the resolution context and is describe-time only.
		method.ExampleArguments = ExampleArgumentsFor(idx, method)
		desc.Methods = append(desc.Methods, method)
		for _, typ := range referencedMethodTypes(method, method.ReturnType) {
			if schema, ok := resolveType(idx, typ, method.Package, method.Imports); ok {
				addDescribedType(idx, desc.Types, schema)
			}
		}
		for _, p := range method.Parameters {
			for _, typ := range referencedMethodTypes(method, p.Type) {
				if schema, ok := resolveType(idx, typ, method.Package, method.Imports); ok {
					addDescribedType(idx, desc.Types, schema)
				}
			}
		}
	}
	if len(desc.Methods) == 0 {
		if serviceFound && methodFilter != "" {
			return desc, fmt.Errorf("method %q not found in service %q", methodFilter, service)
		}
		return desc, fmt.Errorf("service %q not found", service)
	}
	if declared := SelectDeclaredFormat(idx, service); len(declared.Declarations) > 0 {
		desc.Publish = &declared
	}
	desc.Stats["methodCount"] = len(desc.Methods)
	desc.Stats["typeCount"] = len(desc.Types)
	desc.Stats["warningCount"] = len(desc.Warnings)
	return desc, nil
}

func addDescribedType(idx *Index, out map[string]TypeSchema, schema TypeSchema) {
	if schema.Type == "" {
		return
	}
	if _, exists := out[schema.Type]; exists {
		return
	}
	schema.Traits = nil
	out[schema.Type] = schema
	pkg := packageFromType(schema.Type)
	// Follow the superclass chain so inherited fields are visible: Hessian
	// serializes them, and an agent walks leaf.Extends -> desc.Types[base]. The
	// base ref is written in this type's file, so resolve it with this type's
	// package and imports.
	for _, base := range schema.Extends {
		for _, typ := range referencedTypes(base) {
			parent, ok := resolveType(idx, typ, pkg, schema.Imports)
			if !ok {
				continue
			}
			addDescribedType(idx, out, parent)
		}
	}
	for _, field := range schema.Fields {
		for _, typ := range referencedTypes(field.Type) {
			child, ok := resolveType(idx, typ, pkg, schema.Imports)
			if !ok {
				continue
			}
			addDescribedType(idx, out, child)
		}
	}
}

func packageFromType(fqn string) string {
	if i := strings.LastIndex(fqn, "."); i >= 0 {
		return fqn[:i]
	}
	return ""
}

func resolveType(idx *Index, typ string, pkg string, imports map[string]string) (TypeSchema, bool) {
	base := eraseGeneric(cleanType(typ))
	if isBuiltin(base) {
		return TypeSchema{Type: base, Kind: "builtin"}, true
	}
	if schema, ok := idx.Types[base]; ok {
		return schema, true
	}
	if !strings.Contains(base, ".") {
		if imported, ok := imports[base]; ok {
			if schema, ok := idx.Types[imported]; ok {
				return schema, true
			}
			return TypeSchema{Type: imported, Kind: "external", Unresolved: true}, true
		}
		fqn := pkg + "." + base
		if schema, ok := idx.Types[fqn]; ok {
			return schema, true
		}
		return TypeSchema{Type: base, Kind: "external", Unresolved: true}, true
	}
	return TypeSchema{Type: base, Kind: "external", Unresolved: true}, true
}

func referencedTypes(typ string) []string {
	seen := map[string]bool{}
	var out []string
	var current []rune
	flush := func() {
		if len(current) == 0 {
			return
		}
		token := string(current)
		current = nil
		if token == "" || token == "extends" || token == "super" || seen[token] || isBuiltin(token) {
			return
		}
		seen[token] = true
		out = append(out, token)
	}
	for _, r := range typ {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '.' {
			current = append(current, r)
		} else {
			flush()
		}
	}
	flush()
	return out
}

func referencedMethodTypes(method Method, typ string) []string {
	excluded := make(map[string]bool, len(method.TypeParams))
	for _, name := range method.TypeParams {
		excluded[name] = true
	}
	refs := referencedTypes(typ)
	out := refs[:0]
	for _, ref := range refs {
		if !excluded[ref] {
			out = append(out, ref)
		}
	}
	return out
}

// cleanType / eraseGeneric 仍被 resolveType / referencedTypes 用着:它们处理 schema
// 内部已组装好的 TypeRef.String() 字符串(不再用于解析源码)。 等 resolveType 完全迁到
// javaparser 时这两个也可删。 splitCommaAware 在 regex parser 退场后已无调用方,已移除。
func cleanType(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "final ")
	s = strings.ReplaceAll(s, "\n", "")
	s = strings.Join(strings.Fields(s), " ")
	return strings.TrimSpace(s)
}

func eraseGeneric(s string) string {
	if idx := strings.Index(s, "<"); idx >= 0 {
		return strings.TrimSpace(s[:idx])
	}
	return strings.TrimSuffix(s, "[]")
}

func matchesAnyPrefix(service string, prefixes []string) bool {
	if len(prefixes) == 0 {
		return true
	}
	for _, prefix := range prefixes {
		if strings.HasPrefix(service, prefix) {
			return true
		}
	}
	return false
}

func shouldIgnoreDir(name string) bool {
	switch name {
	case "target", "build", ".git", ".idea", "node_modules":
		return true
	default:
		return false
	}
}

func isControlKeyword(s string) bool {
	switch s {
	case "if", "for", "while", "switch", "catch", "return", "new":
		return true
	default:
		return false
	}
}

func isBuiltin(s string) bool {
	switch s {
	case "void", "boolean", "byte", "short", "int", "long", "float", "double", "char",
		"Boolean", "Byte", "Short", "Integer", "Long", "Float", "Double", "Character",
		"String", "Object", "java.lang.String", "java.math.BigDecimal", "java.util.Date",
		"Date", "BigDecimal":
		return true
	default:
		return false
	}
}
