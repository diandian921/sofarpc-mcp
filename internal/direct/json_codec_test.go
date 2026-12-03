package direct

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"regexp"
	"strings"
	"testing"
	"time"
)

type capturedRequest struct {
	codec   byte
	id      uint32
	class   string
	headers map[string]string
	content []byte
}

func readCapturedRequest(r io.Reader) (capturedRequest, error) {
	fixed := make([]byte, requestHeaderLen)
	if _, err := io.ReadFull(r, fixed); err != nil {
		return capturedRequest{}, err
	}
	classLen := int(binary.BigEndian.Uint16(fixed[14:16]))
	headerLen := int(binary.BigEndian.Uint16(fixed[16:18]))
	contentLen := int(binary.BigEndian.Uint32(fixed[18:22]))
	body := make([]byte, classLen+headerLen+contentLen)
	if _, err := io.ReadFull(r, body); err != nil {
		return capturedRequest{}, err
	}
	headers, err := decodeSimpleMapStrict(body[classLen : classLen+headerLen])
	if err != nil {
		return capturedRequest{}, err
	}
	return capturedRequest{
		codec:   fixed[9],
		id:      binary.BigEndian.Uint32(fixed[5:9]),
		class:   string(body[:classLen]),
		headers: headers,
		content: body[classLen+headerLen:],
	}, nil
}

type frameSpec struct {
	codec   byte
	status  uint16
	header  []byte
	content []byte
	idDelta uint32
}

func writeFrame(w io.Writer, id uint32, f frameSpec) error {
	classBytes := []byte(responseClass)
	fixed := make([]byte, responseHeaderLen)
	fixed[0] = protocolCodeV1
	fixed[1] = responseType
	binary.BigEndian.PutUint16(fixed[2:4], cmdRPCResponse)
	fixed[4] = cmdVersion
	binary.BigEndian.PutUint32(fixed[5:9], id+f.idDelta)
	fixed[9] = f.codec
	binary.BigEndian.PutUint16(fixed[10:12], f.status)
	binary.BigEndian.PutUint16(fixed[12:14], uint16(len(classBytes)))
	binary.BigEndian.PutUint16(fixed[14:16], uint16(len(f.header)))
	binary.BigEndian.PutUint32(fixed[16:20], uint32(len(f.content)))
	for _, part := range [][]byte{fixed, classBytes, f.header, f.content} {
		if _, err := w.Write(part); err != nil {
			return err
		}
	}
	return nil
}

// jsonServer accepts one connection, captures the request and replies with
// reply (nil reply closes the connection without answering).
func jsonServer(t *testing.T, reply *frameSpec) (string, <-chan capturedRequest, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	got := make(chan capturedRequest, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		req, err := readCapturedRequest(conn)
		if err != nil {
			return
		}
		got <- req
		if reply != nil {
			_ = writeFrame(conn, req.id, *reply)
		}
	}()
	return ln.Addr().String(), got, func() {
		_ = ln.Close()
		<-done
	}
}

func jsonRequest(addr string, args ...interface{}) Request {
	types := make([]string, len(args))
	for i := range types {
		types[i] = "java.lang.Object"
	}
	return Request{
		Address: addr, Service: "com.x.FileSystemService", Method: "getFiles",
		ArgTypes: types, JSONArgs: args, Serialization: SerializationJSON,
		AppName: "sofarpc-agent", Attachments: map[string]string{"tenant": "t1"},
		Timeout: 2 * time.Second,
	}
}

func TestEncodeJSONArgsShapes(t *testing.T) {
	cases := []struct {
		args []interface{}
		want string
	}{
		{nil, `[]`},
		{[]interface{}{[]interface{}{json.Number("101"), json.Number("9007199254740993")}}, `[101,9007199254740993]`},
		{[]interface{}{map[string]interface{}{"a": "<x>"}}, `{"a":"<x>"}`},
		{[]interface{}{json.Number("1"), "s", nil}, `[1,"s",null]`},
		{[]interface{}{nil}, `null`},
	}
	for _, tc := range cases {
		got, err := encodeJSONArgs(tc.args)
		if err != nil || string(got) != tc.want {
			t.Errorf("encodeJSONArgs(%v) = %q, %v; want %q", tc.args, got, err, tc.want)
		}
	}
}

func TestInvokeJSONSendsPlainJSONFrame(t *testing.T) {
	reply := &frameSpec{codec: codecJSON, content: []byte(`{"code":0,"data":[{"fileId":9007199254740993,"fields":{"items":1}}]}`)}
	addr, got, stop := jsonServer(t, reply)
	defer stop()

	out, err := Invoke(context.Background(), jsonRequest(addr, []interface{}{json.Number("101"), json.Number("9007199254740993")}))
	if err != nil {
		t.Fatalf("Invoke: %v", err)
	}
	req := <-got
	if req.codec != codecJSON || req.class != requestClass {
		t.Errorf("codec/class = %d/%s", req.codec, req.class)
	}
	if string(req.content) != `[101,9007199254740993]` {
		t.Errorf("body = %s", req.content)
	}
	for _, key := range []string{"sofa_head_generic_type", "generic.revise"} {
		if _, ok := req.headers[key]; ok {
			t.Errorf("JSON request carries generic header %s", key)
		}
	}
	want := map[string]string{
		"service":                       "com.x.FileSystemService:1.0",
		"sofa_head_method_name":         "getFiles",
		"sofa_head_target_service":      "com.x.FileSystemService:1.0",
		"sofa_head_target_app":          "sofarpc-agent",
		"type":                          "sync",
		"rpc_trace_context.sofaRpcId":   "0",
		"rpc_req_baggage.tenant":        "t1",
		"rpc_trace_context.sofaTraceId": out.TraceID,
	}
	for k, v := range want {
		if req.headers[k] != v {
			t.Errorf("header %s = %q, want %q", k, req.headers[k], v)
		}
	}
	if !regexp.MustCompile(`^[0-9a-f]{8}[0-9]{13}[0-9]{4}[0-9]+$`).MatchString(out.TraceID) {
		t.Errorf("trace id %q is not SOFATracer-shaped", out.TraceID)
	}
	if !out.WriteAttempted || out.ResponseCodec != codecJSON || out.RequestID != req.id {
		t.Errorf("outcome = %+v", out)
	}
	data := out.AppResponse.(map[string]interface{})["data"].([]interface{})[0].(map[string]interface{})
	if data["fileId"] != json.Number("9007199254740993") {
		t.Errorf("fileId = %#v", data["fileId"])
	}
	if _, ok := data["fields"].(map[string]interface{}); !ok {
		t.Errorf("business key fields not preserved: %#v", data)
	}
}

func TestInvokeJSONZeroArgsSendsEmptyArray(t *testing.T) {
	addr, got, stop := jsonServer(t, &frameSpec{codec: codecJSON, content: []byte(`null`)})
	defer stop()
	req := jsonRequest(addr)
	out, err := Invoke(context.Background(), req)
	if err != nil || out.AppResponse != nil {
		t.Fatalf("Invoke = %+v, %v", out, err)
	}
	if body := (<-got).content; string(body) != `[]` {
		t.Errorf("body = %s", body)
	}
}

func TestInvokeJSONResponseCases(t *testing.T) {
	header := encodeSimpleMap(map[string]string{headResponseError: "true"})
	cases := []struct {
		name      string
		reply     frameSpec
		wantErr   string
		wantRemot bool
	}{
		{"error header with message", frameSpec{codec: codecJSON, header: header, content: []byte(`"boom"`)}, "boom", true},
		{"error header with null", frameSpec{codec: codecJSON, header: header, content: []byte(`null`)}, "sofa_head_response_error=true", true},
		{"error header with empty string", frameSpec{codec: codecJSON, header: header, content: []byte(`""`)}, "sofa_head_response_error=true", true},
		{"non-zero status with hessian codec", frameSpec{codec: codecHessian2, status: 17, content: []byte{0x4f}}, "BOLT response status 17", true},
		{"success with wrong codec", frameSpec{codec: codecHessian2, content: []byte(`{}`)}, "unexpected BOLT response codec 1", false},
		{"truncated header", frameSpec{codec: codecJSON, header: append(encodeSimpleMap(map[string]string{"k": "v"}), 0, 0, 0, 9, 'x'), content: []byte(`{}`)}, "decode JSON response header", false},
		{"malformed body", frameSpec{codec: codecJSON, content: []byte(`{"a":`)}, "decode JSON response body", false},
		{"trailing data", frameSpec{codec: codecJSON, content: []byte(`{} {}`)}, "trailing data", false},
		{"request id mismatch", frameSpec{codec: codecJSON, content: []byte(`{}`), idDelta: 1}, "does not match request id", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reply := tc.reply
			addr, _, stop := jsonServer(t, &reply)
			defer stop()
			out, err := Invoke(context.Background(), jsonRequest(addr, json.Number("1")))
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want %q", err, tc.wantErr)
			}
			var remote *RemoteError
			if errors.As(err, &remote) != tc.wantRemot {
				t.Errorf("remote error = %v, want %v", errors.As(err, &remote), tc.wantRemot)
			}
			if !out.WriteAttempted || out.RequestID == 0 {
				t.Errorf("outcome after response = %+v", out)
			}
		})
	}
}

func TestInvokeReportsWriteAttemptForSendState(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	out, err := Invoke(context.Background(), jsonRequest(addr, json.Number("1")))
	var connectErr *ConnectError
	if !errors.As(err, &connectErr) || out.WriteAttempted {
		t.Fatalf("dial failure: out=%+v err=%v", out, err)
	}

	addr, _, stop := jsonServer(t, nil)
	defer stop()
	out, err = Invoke(context.Background(), jsonRequest(addr, json.Number("1")))
	if err == nil || !strings.Contains(err.Error(), "read response header") || !out.WriteAttempted {
		t.Fatalf("EOF after write: out=%+v err=%v", out, err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	out, err = Invoke(ctx, jsonRequest("127.0.0.1:1", json.Number("1")))
	if !errors.Is(err, context.Canceled) || out.WriteAttempted {
		t.Fatalf("canceled before dial: out=%+v err=%v", out, err)
	}
}

func TestInvokeHessianFrameKeepsGenericHeadersAndCodec(t *testing.T) {
	addr, got, stop := jsonServer(t, &frameSpec{codec: codecHessian2, content: successResponse(t, "ok")})
	defer stop()
	out, err := Invoke(context.Background(), Request{
		Address: addr, Service: "com.x.Svc", Method: "m", Timeout: 2 * time.Second, AppName: "a",
	})
	if err != nil || out.AppResponse != "ok" || out.TraceID != "" {
		t.Fatalf("Invoke = %+v, %v", out, err)
	}
	req := <-got
	if req.codec != codecHessian2 || req.headers["sofa_head_generic_type"] != genericType || req.headers["generic.revise"] != "true" {
		t.Errorf("hessian frame = codec %d headers %v", req.codec, req.headers)
	}
	if _, ok := req.headers[traceIDHeader]; ok {
		t.Errorf("hessian request carries a trace header")
	}
}

func TestNextTraceCounterCycles(t *testing.T) {
	traceCounter.Store(traceCounterMax - 1)
	if got := nextTraceCounter(); got != traceCounterMax {
		t.Fatalf("next = %d", got)
	}
	if got := nextTraceCounter(); got != traceCounterMin {
		t.Fatalf("wrap = %d", got)
	}
}
