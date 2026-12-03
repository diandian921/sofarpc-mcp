package schema

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// Serialization formats a declaration can select.
const (
	FormatHessian2 = "hessian2"
	FormatJSON     = "json"
)

// Declaration statuses for one service interface.
const (
	// DeclaredFormatNone: no default-identity BOLT binding is declared for the interface.
	DeclaredFormatNone = "none"
	// DeclaredFormatUnspecified: BOLT bindings exist but none names a format.
	DeclaredFormatUnspecified = "unspecified"
	// DeclaredFormatDeclared: every BOLT binding names the same supported format.
	DeclaredFormatDeclared = "declared"
	// DeclaredFormatConflict: BOLT bindings name different formats, or some omit it.
	DeclaredFormatConflict = "conflict"
	// DeclaredFormatUnsupported: the declared format is not hessian, hessian2 or json.
	DeclaredFormatUnsupported = "unsupported"
	// DeclaredFormatUnresolved: a matching declaration or binding cannot be read.
	DeclaredFormatUnresolved = "unresolved"
	// DeclaredFormatOtherIdentity: declarations exist only under a non-default uniqueId.
	DeclaredFormatOtherIdentity = "other-identity"
)

// DeclarationRef is a declaration shown to callers, with a workspace-relative path.
type DeclarationRef struct {
	File           string `json:"file"`
	Line           int    `json:"line"`
	Implementation string `json:"implementation"`
	BindingType    string `json:"bindingType,omitempty"`
	SerializeType  string `json:"serializeType,omitempty"`
	UniqueID       string `json:"uniqueId,omitempty"`
	Unresolved     string `json:"unresolved,omitempty"`
}

// DeclaredFormat is what the local publish declarations say about one interface.
// Format is set only when Status is DeclaredFormatDeclared.
type DeclaredFormat struct {
	Status       string           `json:"status"`
	Format       string           `json:"format,omitempty"`
	Reason       string           `json:"reason,omitempty"`
	Declarations []DeclarationRef `json:"declarations,omitempty"`
}

// Usable reports whether the declaration decides a format.
func (d DeclaredFormat) Usable() bool {
	return d.Status == DeclaredFormatDeclared
}

// Ambiguous reports whether declarations exist but cannot be followed, which
// callers surface as a warning.
func (d DeclaredFormat) Ambiguous() bool {
	switch d.Status {
	case DeclaredFormatConflict, DeclaredFormatUnsupported, DeclaredFormatUnresolved, DeclaredFormatOtherIdentity:
		return true
	}
	return false
}

// SelectDeclaredFormat reads the @SofaService declarations for an interface
// published under the default identity (no uniqueId) over BOLT.
func SelectDeclaredFormat(idx *Index, service string) DeclaredFormat {
	if idx == nil {
		return DeclaredFormat{Status: DeclaredFormatNone}
	}
	var matched []PublishDeclaration
	for _, d := range idx.Declarations {
		if d.Interface == service {
			matched = append(matched, d)
		}
	}
	out := DeclaredFormat{Status: DeclaredFormatNone}
	if len(matched) == 0 {
		return out
	}
	out.Declarations = declarationRefs(idx.Project.WorkspaceRoot, matched)
	for _, d := range matched {
		if d.Unresolved != "" {
			out.Status = DeclaredFormatUnresolved
			out.Reason = fmt.Sprintf("declaration at %s:%d cannot be read (%s)", relPath(idx.Project.WorkspaceRoot, d.SourceFile), d.Line, d.Unresolved)
			return out
		}
	}
	var values []string
	hasDefaultIdentity := false
	for _, d := range matched {
		if strings.TrimSpace(d.UniqueID) != "" {
			continue
		}
		hasDefaultIdentity = true
		for _, b := range d.Bindings {
			if b.Unresolved {
				out.Status = DeclaredFormatUnresolved
				out.Reason = fmt.Sprintf("binding at %s:%d is not a string literal", relPath(idx.Project.WorkspaceRoot, d.SourceFile), d.Line)
				return out
			}
			if b.BindingType != "bolt" {
				continue
			}
			values = append(values, normalizeSerializeType(b.SerializeType))
		}
	}
	if !hasDefaultIdentity {
		out.Status = DeclaredFormatOtherIdentity
		out.Reason = "declarations use a non-default uniqueId; calls address the default identity"
		return out
	}
	if len(values) == 0 {
		return out
	}
	return decideFormat(out, values)
}

func decideFormat(out DeclaredFormat, values []string) DeclaredFormat {
	distinct := map[string]bool{}
	for _, v := range values {
		distinct[v] = true
	}
	if len(distinct) > 1 {
		out.Status = DeclaredFormatConflict
		out.Reason = "BOLT bindings declare different formats: " + strings.Join(sortedKeys(distinct), ", ")
		return out
	}
	switch v := values[0]; v {
	case "":
		out.Status = DeclaredFormatUnspecified
	case FormatHessian2, FormatJSON:
		out.Status = DeclaredFormatDeclared
		out.Format = v
	default:
		out.Status = DeclaredFormatUnsupported
		out.Reason = fmt.Sprintf("declared serializeType %q is not supported (hessian, hessian2, json)", v)
	}
	return out
}

// normalizeSerializeType maps the SOFARPC alias "hessian" onto hessian2 (both
// use codec 1). Values are compared case-sensitively, as SOFARPC looks them up.
func normalizeSerializeType(v string) string {
	if v == "hessian" {
		return FormatHessian2
	}
	return v
}

func declarationRefs(root string, decls []PublishDeclaration) []DeclarationRef {
	out := make([]DeclarationRef, 0, len(decls))
	for _, d := range decls {
		base := DeclarationRef{
			File: relPath(root, d.SourceFile), Line: d.Line, Implementation: d.Implementation,
			UniqueID: d.UniqueID, Unresolved: d.Unresolved,
		}
		if len(d.Bindings) == 0 {
			out = append(out, base)
			continue
		}
		for _, b := range d.Bindings {
			ref := base
			ref.BindingType = b.BindingType
			ref.SerializeType = b.SerializeType
			out = append(out, ref)
		}
	}
	return out
}

func relPath(root, path string) string {
	if root == "" {
		return filepath.ToSlash(path)
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || strings.HasPrefix(rel, "..") {
		return filepath.ToSlash(path)
	}
	return filepath.ToSlash(rel)
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		if k == "" {
			k = "(omitted)"
		}
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
