package app

import (
	"context"

	"github.com/diandian921/sofarpc-mcp/internal/direct"
	"github.com/diandian921/sofarpc-mcp/internal/schema"
)

// Sources of a serialization choice.
const (
	SerializationSourceDeclaration = "declaration"
	SerializationSourceDefault     = "default"
)

// Warning codes attached to a serialization choice.
const (
	WarnDeclarationUnavailable = "SERIALIZATION_DECLARATION_UNAVAILABLE"
	WarnDeclarationNotUsed     = "SERIALIZATION_DECLARATION_NOT_USED"
	WarnJSONNotAdmitted        = "SERIALIZATION_JSON_NOT_ADMITTED"
	WarnJSONScalarCoercion     = "JSON_SCALAR_COERCION"
)

const jsonScalarCoercionMessage = "The target Jackson mapper coerces mismatched scalars by default: fractions into integer types, numbers into enum ordinals, null into primitive 0, strings and numbers into each other. The method runs with the coerced values; check the JSON body before invoking. Numbers bound to BigDecimal are sent as decimal strings, because the mapper would read them as doubles and round them."

// SerializationChoice is the wire format chosen for one call. It is decided
// from the local @SofaService declaration only: JSON when the declaration says
// json and the method passes JSON admission, Hessian2 otherwise.
type SerializationChoice struct {
	Format      string                 `json:"serializeType"`
	Source      string                 `json:"serializeTypeSource"`
	Declaration *schema.DeclaredFormat `json:"declaration,omitempty"`
	Warnings    []PlanWarning          `json:"warnings,omitempty"`
}

// IsJSON reports whether the call is sent as JSON.
func (c SerializationChoice) IsJSON() bool {
	return c.Format == schema.FormatJSON
}

func defaultSerialization() SerializationChoice {
	return SerializationChoice{Format: schema.FormatHessian2, Source: SerializationSourceDefault}
}

// selectSerialization reads the project's declarations for service and, when
// the call goes out as JSON, returns the values to send for raw. A failure to
// load the source index falls back to Hessian2: format selection never adds a
// failure to a call that would otherwise be sent.
func (s *Service) selectSerialization(ctx context.Context, src *planIndex, service, method string, paramTypes []string, raw []interface{}) (SerializationChoice, []interface{}, error) {
	idx, err := src.get()
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return SerializationChoice{}, nil, ctxErr
		}
		choice := defaultSerialization()
		choice.Warnings = []PlanWarning{{
			Code:    WarnDeclarationUnavailable,
			Message: "local source index unavailable; publish declarations were not read, sending Hessian2: " + err.Error(),
		}}
		return choice, nil, nil
	}
	choice, jsonArgs := chooseSerialization(idx, service, method, paramTypes, raw)
	return choice, jsonArgs, nil
}

func chooseSerialization(idx *schema.Index, service, method string, paramTypes []string, raw []interface{}) (SerializationChoice, []interface{}) {
	declared := schema.SelectDeclaredFormat(idx, service)
	choice := defaultSerialization()
	if len(declared.Declarations) > 0 {
		choice.Declaration = &declared
	}
	switch {
	case declared.Usable() && declared.Format == schema.FormatHessian2:
		choice.Source = SerializationSourceDeclaration
	case declared.Usable() && declared.Format == schema.FormatJSON:
		admission := newJSONAdmission(idx)
		m, err := admission.admit(service, method, paramTypes)
		if err != nil {
			msg := err.Error()
			choice.Warnings = append(choice.Warnings, PlanWarning{
				Code:    WarnJSONNotAdmitted,
				Message: "service is declared json but this method cannot be sent as JSON safely; sending Hessian2: " + msg,
				Details: map[string]interface{}{"reason": msg},
			})
			return choice, nil
		}
		choice.Format = schema.FormatJSON
		choice.Source = SerializationSourceDeclaration
		choice.Warnings = append(choice.Warnings, PlanWarning{Code: WarnJSONScalarCoercion, Message: jsonScalarCoercionMessage})
		return choice, admission.jsonArguments(m, raw)
	case declared.Ambiguous():
		choice.Warnings = append(choice.Warnings, PlanWarning{
			Code:    WarnDeclarationNotUsed,
			Message: "local publish declaration not followed (" + declared.Status + "); sending Hessian2: " + declared.Reason,
			Details: map[string]interface{}{"status": declared.Status},
		})
	}
	return choice, nil
}

func directSerialization(choice SerializationChoice) string {
	if choice.IsJSON() {
		return direct.SerializationJSON
	}
	return direct.SerializationHessian2
}
