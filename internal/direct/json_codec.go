package direct

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
)

const (
	headResponseError = "sofa_head_response_error"
	traceIDHeader     = "rpc_trace_context.sofaTraceId"
	rpcIDHeader       = "rpc_trace_context.sofaRpcId"
	rootRPCID         = "0"
)

// buildJSONFrame builds a SOFARPC JSON request: BOLT codec 12, request metadata
// in the BOLT header, and the arguments alone as the body. It carries no Hessian
// generic markers.
func buildJSONFrame(id uint32, req Request, targetService, traceID string) ([]byte, error) {
	content, err := encodeJSONArgs(req.JSONArgs)
	if err != nil {
		return nil, err
	}
	headers := jsonRequestHeader(req.Method, targetService, req.AppName, traceID, req.Attachments)
	return encodeBoltFrame(id, codecJSON, req.Timeout, headers, content)
}

// encodeJSONArgs encodes arguments as the Java JacksonSerializer reads them:
// no arguments as `[]`, one argument as the value itself, several as an array
// in signature order. json.Number values keep their literal digits.
func encodeJSONArgs(args []interface{}) ([]byte, error) {
	var body interface{}
	switch len(args) {
	case 0:
		body = []interface{}{}
	case 1:
		body = args[0]
	default:
		body = args
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(body); err != nil {
		return nil, fmt.Errorf("encode JSON arguments: %w", err)
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// EncodeJSONArgs exposes the JSON request body encoding so a plan preview can
// show the exact bytes that would be sent.
func EncodeJSONArgs(args []interface{}) (string, error) {
	body, err := encodeJSONArgs(args)
	if err != nil {
		return "", err
	}
	return string(body), nil
}

func jsonRequestHeader(method, targetService, appName, traceID string, attachments map[string]string) map[string]string {
	h := map[string]string{
		"service":                  targetService,
		"sofa_head_method_name":    method,
		"sofa_head_target_service": targetService,
		"type":                     invokeTypeSync,
		traceIDHeader:              traceID,
		rpcIDHeader:                rootRPCID,
	}
	if strings.TrimSpace(appName) != "" {
		h["sofa_head_target_app"] = strings.TrimSpace(appName)
	}
	for k, v := range attachments {
		key := strings.TrimSpace(k)
		if key == "" {
			continue
		}
		h[requestBaggageProp+"."+key] = v
	}
	return h
}

// decodeJSONResponse interprets a successful (status 0) JSON response frame.
// The codec must be JSON and the header must parse completely. A true
// sofa_head_response_error header makes the body an error message.
func decodeJSONResponse(resp boltResponse) (interface{}, error) {
	if resp.Codec != codecJSON {
		return nil, fmt.Errorf("unexpected BOLT response codec %d for a JSON request", resp.Codec)
	}
	headers, err := decodeSimpleMapStrict(resp.RawHeader)
	if err != nil {
		return nil, fmt.Errorf("decode JSON response header: %w", err)
	}
	if headers[headResponseError] == "true" {
		return nil, &RemoteError{Message: jsonErrorMessage(resp.Content)}
	}
	return decodeJSONBody(resp.Content)
}

func decodeJSONBody(content []byte) (interface{}, error) {
	if len(bytes.TrimSpace(content)) == 0 {
		return nil, fmt.Errorf("decode JSON response body: empty body")
	}
	dec := json.NewDecoder(bytes.NewReader(content))
	dec.UseNumber()
	var value interface{}
	if err := dec.Decode(&value); err != nil {
		return nil, fmt.Errorf("decode JSON response body: %w", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("decode JSON response body: trailing data after the JSON value")
	}
	return value, nil
}

// jsonErrorMessage reads the error body, which the server writes as a JSON
// string; an empty, null or non-string body still yields an error message.
func jsonErrorMessage(content []byte) string {
	const fallback = "remote JSON response flagged sofa_head_response_error=true"
	var msg *string
	if err := json.Unmarshal(content, &msg); err == nil {
		if msg != nil && strings.TrimSpace(*msg) != "" {
			return strings.TrimSpace(*msg)
		}
		return fallback
	}
	if raw := strings.TrimSpace(string(content)); raw != "" {
		return raw
	}
	return fallback
}

// decodeSimpleMapStrict parses a BOLT header map and fails on a truncated pair
// or trailing bytes.
func decodeSimpleMapStrict(data []byte) (map[string]string, error) {
	out := map[string]string{}
	for offset := 0; offset < len(data); {
		k, next, ok := readSizedString(data, offset)
		if !ok {
			return nil, fmt.Errorf("truncated header key at byte %d of %d", offset, len(data))
		}
		v, after, ok := readSizedString(data, next)
		if !ok {
			return nil, fmt.Errorf("truncated header value for %q at byte %d of %d", k, next, len(data))
		}
		out[k] = v
		offset = after
	}
	return out, nil
}

// sortedExtraKeys returns the keys outside the shared header order, sorted, so
// baggage headers are written deterministically.
func sortedExtraKeys(values map[string]string, seen map[string]bool) []string {
	var extra []string
	for k := range values {
		if !seen[k] {
			extra = append(extra, k)
		}
	}
	sort.Strings(extra)
	return extra
}
