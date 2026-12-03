package direct

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"net"
	"strings"
	"sync/atomic"
	"time"
)

const (
	requestClass  = "com.alipay.sofa.rpc.core.request.SofaRequest"
	responseClass = "com.alipay.sofa.rpc.core.response.SofaResponse"

	defaultVersion = "1.0"
	genericType    = "2"
	invokeTypeSync = "sync"

	protocolCodeV1 byte   = 1
	requestType    byte   = 1
	responseType   byte   = 0
	cmdRPCRequest  uint16 = 1
	cmdRPCResponse uint16 = 2
	cmdVersion     byte   = 1
	codecHessian2  byte   = 1
	codecJSON      byte   = 12
	statusSuccess  uint16 = 0

	requestHeaderLen  = 22
	responseHeaderLen = 20
	maxResponseBytes  = 16 << 20

	requestBaggageProp = "rpc_req_baggage"
)

// DefaultTimeout is the defensive fallback when a request carries no timeout.
// It must stay equal to appconfig.DefaultServerTimeoutMS; a consistency test
// in internal/app enforces that (direct must not import appconfig).
const DefaultTimeout = 5 * time.Second

var requestID atomic.Uint32

func init() {
	requestID.Store(uint32(time.Now().UnixNano()))
}

// Wire formats a Request can use.
const (
	SerializationHessian2 = "hessian2"
	SerializationJSON     = "json"
)

// Request is the pure-Go direct invoke surface. Serialization selects the wire
// format; empty means Hessian2. Hessian2 encodes Args (typed values) against
// ArgTypes; JSON encodes JSONArgs (plain JSON values in signature order).
type Request struct {
	Address       string
	Service       string
	Method        string
	ArgTypes      []string
	Args          []interface{}
	JSONArgs      []interface{}
	Serialization string
	Timeout       time.Duration
	Version       string
	UniqueID      string
	AppName       string
	Attachments   map[string]string
}

// Outcome reports one invocation. RequestID and WriteAttempted are set on every
// return after the frame is built, including failures: WriteAttempted false
// means no byte of the request can have reached the server. ResponseCodec is
// the codec of the response frame, zero when none was read. TraceID is the
// SOFATracer id sent with a JSON request.
type Outcome struct {
	AppResponse    interface{}
	Elapsed        time.Duration
	Diagnostics    map[string]interface{}
	RequestID      uint32
	WriteAttempted bool
	ResponseCodec  byte
	TraceID        string
}

type RemoteError struct {
	Message string
}

func (e *RemoteError) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

type ConnectError struct {
	Address string
	Err     error
}

func (e *ConnectError) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("dial %s: %v", e.Address, e.Err)
}

func (e *ConnectError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// Invoke sends one SOFARPC invocation over direct BOLT: a Hessian2 generic
// invocation, or a plain JSON invocation when req.Serialization is JSON. The
// request is written at most once; no failure leads to a resend.
func Invoke(ctx context.Context, req Request) (Outcome, error) {
	if err := validateRequest(req); err != nil {
		return Outcome{}, err
	}
	if req.Timeout <= 0 {
		req.Timeout = DefaultTimeout
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, req.Timeout)
		defer cancel()
	}

	id := nextRequestID()
	targetService := targetServiceName(req.Service, req.Version, req.UniqueID)
	out := Outcome{RequestID: id}
	var frame []byte
	var err error
	acceptedCodecs := []byte{codecHessian2}
	if req.Serialization == SerializationJSON {
		out.TraceID = newTraceID()
		frame, err = buildJSONFrame(id, req, targetService, out.TraceID)
		// Exception frames built by BOLT itself carry the server's default codec 1.
		acceptedCodecs = []byte{codecHessian2, codecJSON}
	} else {
		frame, err = buildHessianFrame(id, req)
	}
	if err != nil {
		return Outcome{}, err
	}

	addr := normalizeAddress(req.Address)
	start := time.Now()
	resp, attempted, err := roundTrip(ctx, addr, frame, acceptedCodecs)
	out.Elapsed = time.Since(start)
	out.WriteAttempted = attempted
	if err != nil {
		return out, err
	}
	out.ResponseCodec = resp.Codec
	out.Diagnostics = responseDiagnostics(resp, targetService, id)
	if resp.RequestID != id {
		return out, fmt.Errorf("response request id %d does not match request id %d", resp.RequestID, id)
	}
	if resp.Status != statusSuccess {
		return out, &RemoteError{Message: fmt.Sprintf("BOLT response status %d (%s)", resp.Status, resp.Class)}
	}
	if req.Serialization == SerializationJSON {
		value, err := decodeJSONResponse(resp)
		if err != nil {
			return out, err
		}
		out.AppResponse = value
		return out, nil
	}
	decoded, err := decodeSofaResponse(resp.Content)
	if err != nil {
		return out, err
	}
	if decoded.IsError || strings.TrimSpace(decoded.ErrorMsg) != "" {
		msg := strings.TrimSpace(decoded.ErrorMsg)
		if msg == "" {
			msg = "remote response flagged isError=true"
		}
		return out, &RemoteError{Message: msg}
	}
	out.AppResponse = decoded.AppResponse
	return out, nil
}

func buildHessianFrame(id uint32, req Request) ([]byte, error) {
	content, targetService, err := buildRequestContent(req)
	if err != nil {
		return nil, err
	}
	return encodeBoltRequest(id, req.Timeout, requestHeader(req.Method, targetService, req.AppName), content)
}

func validateRequest(req Request) error {
	if strings.TrimSpace(req.Address) == "" {
		return fmt.Errorf("address is required")
	}
	if strings.TrimSpace(req.Service) == "" {
		return fmt.Errorf("service is required")
	}
	if strings.TrimSpace(req.Method) == "" {
		return fmt.Errorf("method is required")
	}
	if req.Serialization == SerializationJSON {
		if len(req.ArgTypes) != len(req.JSONArgs) {
			return fmt.Errorf("argTypes length (%d) does not match JSON args length (%d)", len(req.ArgTypes), len(req.JSONArgs))
		}
		return nil
	}
	if req.Serialization != "" && req.Serialization != SerializationHessian2 {
		return fmt.Errorf("unsupported serialization %q", req.Serialization)
	}
	if len(req.ArgTypes) != len(req.Args) {
		return fmt.Errorf("argTypes length (%d) does not match args length (%d)", len(req.ArgTypes), len(req.Args))
	}
	return nil
}

func nextRequestID() uint32 {
	for {
		id := requestID.Add(1)
		if id != 0 {
			return id
		}
	}
}

func buildRequestContent(req Request) ([]byte, string, error) {
	targetService := targetServiceName(req.Service, req.Version, req.UniqueID)
	props := requestProps(req.Attachments)
	w := newWriter()
	if err := w.writeObject(requestClass,
		[]string{"targetAppName", "methodName", "targetServiceUniqueName", "requestProps", "methodArgSigs"},
		[]interface{}{nil, req.Method, targetService, props, append([]string(nil), req.ArgTypes...)}); err != nil {
		return nil, "", err
	}
	for i, arg := range req.Args {
		argType := ""
		if i < len(req.ArgTypes) {
			argType = req.ArgTypes[i]
		}
		if err := w.writeValueWithType(argType, arg); err != nil {
			return nil, "", fmt.Errorf("encode arg %d: %w", i, err)
		}
	}
	return w.bytes(), targetService, nil
}

func requestProps(attachments map[string]string) map[string]interface{} {
	props := make(map[string]interface{}, 4)
	baggage := make(map[string]string, len(attachments))
	for k, v := range attachments {
		key := strings.TrimSpace(k)
		if key == "" {
			continue
		}
		baggage[key] = v
	}
	if len(baggage) > 0 {
		props[requestBaggageProp] = baggage
	}
	props["sofa_head_generic_type"] = genericType
	props["type"] = invokeTypeSync
	props["generic.revise"] = "true"
	return props
}

func targetServiceName(service, version, uniqueID string) string {
	version = strings.TrimSpace(version)
	if version == "" {
		version = defaultVersion
	}
	out := strings.TrimSpace(service) + ":" + version
	if strings.TrimSpace(uniqueID) != "" {
		out += ":" + strings.TrimSpace(uniqueID)
	}
	return out
}

// requestHeader builds the BOLT request headers. Keys here must stay a subset of
// boltHeaderOrder so their on-wire order is deterministic.
func requestHeader(method, targetService, appName string) map[string]string {
	h := map[string]string{
		"service":                  targetService,
		"sofa_head_method_name":    method,
		"sofa_head_target_service": targetService,
		"sofa_head_generic_type":   genericType,
		"type":                     invokeTypeSync,
		"generic.revise":           "true",
	}
	if strings.TrimSpace(appName) != "" {
		h["sofa_head_target_app"] = strings.TrimSpace(appName)
	}
	return h
}

func encodeBoltRequest(id uint32, timeout time.Duration, headers map[string]string, content []byte) ([]byte, error) {
	return encodeBoltFrame(id, codecHessian2, timeout, headers, content)
}

func encodeBoltFrame(id uint32, codec byte, timeout time.Duration, headers map[string]string, content []byte) ([]byte, error) {
	headerBytes := encodeSimpleMap(headers)
	classBytes := []byte(requestClass)
	// The BOLT frame stores class/header lengths as uint16 and content length as
	// uint32; reject oversize inputs instead of silently truncating them into a
	// malformed frame.
	if len(classBytes) > math.MaxUint16 {
		return nil, fmt.Errorf("request class length %d exceeds uint16", len(classBytes))
	}
	if len(headerBytes) > math.MaxUint16 {
		return nil, fmt.Errorf("request header length %d exceeds uint16", len(headerBytes))
	}
	if int64(len(content)) > math.MaxUint32 {
		return nil, fmt.Errorf("request content length %d exceeds uint32", len(content))
	}
	frame := make([]byte, requestHeaderLen+len(classBytes)+len(headerBytes)+len(content))
	frame[0] = protocolCodeV1
	frame[1] = requestType
	binary.BigEndian.PutUint16(frame[2:4], cmdRPCRequest)
	frame[4] = cmdVersion
	binary.BigEndian.PutUint32(frame[5:9], id)
	frame[9] = codec
	binary.BigEndian.PutUint32(frame[10:14], uint32(timeout/time.Millisecond))
	binary.BigEndian.PutUint16(frame[14:16], uint16(len(classBytes)))
	binary.BigEndian.PutUint16(frame[16:18], uint16(len(headerBytes)))
	binary.BigEndian.PutUint32(frame[18:22], uint32(len(content)))
	offset := requestHeaderLen
	copy(frame[offset:], classBytes)
	offset += len(classBytes)
	copy(frame[offset:], headerBytes)
	offset += len(headerBytes)
	copy(frame[offset:], content)
	return frame, nil
}

// roundTrip writes frame once and reads one response frame. The returned bool
// reports whether the write was attempted: false only when failing before the
// first write (dial, deadline setup, or cancellation noticed before writing).
func roundTrip(ctx context.Context, addr string, frame []byte, acceptedCodecs []byte) (boltResponse, bool, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return boltResponse{}, false, &ConnectError{Address: addr, Err: err}
	}
	defer conn.Close()
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-done:
		}
	}()
	defer close(done)
	if deadline, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(deadline); err != nil {
			return boltResponse{}, false, err
		}
	}
	if err := ctx.Err(); err != nil {
		return boltResponse{}, false, err
	}
	if _, err := conn.Write(frame); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return boltResponse{}, true, ctxErr
		}
		return boltResponse{}, true, fmt.Errorf("write request: %w", err)
	}
	resp, err := readBoltFrame(conn, acceptedCodecs)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return boltResponse{}, true, ctxErr
		}
	}
	return resp, true, err
}

type boltResponse struct {
	RequestID uint32
	Status    uint16
	Class     string
	Headers   map[string]string
	RawHeader []byte
	Content   []byte
	Codec     byte
}

// readBoltFrame reads one bounded response frame whose codec is one of
// acceptedCodecs. Header bytes are kept raw so a caller can parse them strictly.
func readBoltFrame(r io.Reader, acceptedCodecs []byte) (boltResponse, error) {
	fixed := make([]byte, responseHeaderLen)
	if _, err := io.ReadFull(r, fixed); err != nil {
		return boltResponse{}, fmt.Errorf("read response header: %w", err)
	}
	if fixed[0] != protocolCodeV1 || fixed[1] != responseType {
		return boltResponse{}, fmt.Errorf("unexpected BOLT response header")
	}
	if binary.BigEndian.Uint16(fixed[2:4]) != cmdRPCResponse || fixed[4] != cmdVersion {
		return boltResponse{}, fmt.Errorf("unexpected BOLT response command")
	}
	if !containsCodec(acceptedCodecs, fixed[9]) {
		return boltResponse{}, fmt.Errorf("unsupported BOLT response codec %d", fixed[9])
	}
	classLen := int(binary.BigEndian.Uint16(fixed[12:14]))
	headerLen := int(binary.BigEndian.Uint16(fixed[14:16]))
	contentLen := int(binary.BigEndian.Uint32(fixed[16:20]))
	total := classLen + headerLen + contentLen
	if total > maxResponseBytes {
		return boltResponse{}, fmt.Errorf("response body length %d exceeds limit %d", total, maxResponseBytes)
	}
	body := make([]byte, total)
	if _, err := io.ReadFull(r, body); err != nil {
		return boltResponse{}, fmt.Errorf("read response body: %w", err)
	}
	headerStart := classLen
	contentStart := classLen + headerLen
	return boltResponse{
		RequestID: binary.BigEndian.Uint32(fixed[5:9]),
		Status:    binary.BigEndian.Uint16(fixed[10:12]),
		Class:     string(body[:classLen]),
		Headers:   decodeSimpleMap(body[headerStart:contentStart]),
		RawHeader: append([]byte(nil), body[headerStart:contentStart]...),
		Content:   append([]byte(nil), body[contentStart:]...),
		Codec:     fixed[9],
	}, nil
}

func containsCodec(codecs []byte, codec byte) bool {
	for _, c := range codecs {
		if c == codec {
			return true
		}
	}
	return false
}

func encodeSimpleMap(values map[string]string) []byte {
	if len(values) == 0 {
		return nil
	}
	keys := orderedHeaderKeys(values)
	out := make([]byte, 0, len(values)*24)
	for _, k := range keys {
		out = appendSizedString(out, k)
		out = appendSizedString(out, values[k])
	}
	return out
}

// decodeSimpleMap parses the best-effort BOLT header map. Headers are diagnostic
// only, so a truncated/garbled tail stops parsing and returns whatever prefix was
// well-formed rather than failing the whole response. Empty input returns nil to
// mirror encodeSimpleMap's empty-input encoding.
func decodeSimpleMap(data []byte) map[string]string {
	if len(data) == 0 {
		return nil
	}
	out := map[string]string{}
	for offset := 0; offset+4 <= len(data); {
		k, next, ok := readSizedString(data, offset)
		if !ok {
			return out
		}
		v, after, ok := readSizedString(data, next)
		if !ok {
			return out
		}
		out[k] = v
		offset = after
	}
	return out
}

func appendSizedString(dst []byte, s string) []byte {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], uint32(len(s)))
	dst = append(dst, b[:]...)
	dst = append(dst, s...)
	return dst
}

func readSizedString(data []byte, offset int) (string, int, bool) {
	if len(data[offset:]) < 4 {
		return "", offset, false
	}
	size := int(binary.BigEndian.Uint32(data[offset : offset+4]))
	offset += 4
	if size < 0 || len(data[offset:]) < size {
		return "", offset, false
	}
	return string(data[offset : offset+size]), offset + size, true
}

// boltHeaderOrder is the single source of truth for BOLT request-header key
// order on the wire. requestHeader populates a subset of these keys; keep the two
// in sync when adding a header.
var boltHeaderOrder = []string{
	"service",
	"sofa_head_method_name",
	"sofa_head_target_service",
	"sofa_head_generic_type",
	"type",
	"generic.revise",
	"sofa_head_target_app",
	traceIDHeader,
	rpcIDHeader,
}

func orderedHeaderKeys(values map[string]string) []string {
	preferred := boltHeaderOrder
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, k := range preferred {
		if _, ok := values[k]; ok {
			out = append(out, k)
			seen[k] = true
		}
	}
	return append(out, sortedExtraKeys(values, seen)...)
}

func normalizeAddress(address string) string {
	address = strings.TrimSpace(address)
	address = strings.TrimPrefix(address, "bolt://")
	return address
}

func responseDiagnostics(resp boltResponse, targetService string, id uint32) map[string]interface{} {
	return map[string]interface{}{
		"transport":               "go-direct-bolt",
		"requestId":               id,
		"responseRequestId":       resp.RequestID,
		"targetServiceUniqueName": targetService,
		"responseStatus":          resp.Status,
		"responseClass":           resp.Class,
		"responseCodec":           resp.Codec,
		"responseContentLength":   len(resp.Content),
	}
}
