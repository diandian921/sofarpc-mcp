package app

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/diandian921/sofarpc-mcp/internal/presentation"
)

// boltReplyServer reads one request frame and answers with a response frame of
// the given codec, status and body, or closes without answering when reply is
// false. It returns the captured request codec and body.
func boltReplyServer(t *testing.T, reply bool, codec byte, status uint16, body string) (string, <-chan [2][]byte) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	got := make(chan [2][]byte, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		fixed := make([]byte, 22)
		if _, err := io.ReadFull(conn, fixed); err != nil {
			return
		}
		classLen := int(binary.BigEndian.Uint16(fixed[14:16]))
		headerLen := int(binary.BigEndian.Uint16(fixed[16:18]))
		contentLen := int(binary.BigEndian.Uint32(fixed[18:22]))
		rest := make([]byte, classLen+headerLen+contentLen)
		if _, err := io.ReadFull(conn, rest); err != nil {
			return
		}
		got <- [2][]byte{{fixed[9]}, rest[classLen+headerLen:]}
		if !reply {
			return
		}
		class := []byte("com.alipay.sofa.rpc.core.response.SofaResponse")
		out := make([]byte, 20)
		out[0], out[1] = 1, 0
		binary.BigEndian.PutUint16(out[2:4], 2)
		out[4] = 1
		copy(out[5:9], fixed[5:9])
		out[9] = codec
		binary.BigEndian.PutUint16(out[10:12], status)
		binary.BigEndian.PutUint16(out[12:14], uint16(len(class)))
		binary.BigEndian.PutUint32(out[16:20], uint32(len(body)))
		_, _ = conn.Write(append(append(out, class...), body...))
	}()
	return ln.Addr().String(), got
}

func jsonPlan(t *testing.T, addr string) InvocationPlan {
	t.Helper()
	root := serializationWorkspace(t)
	plan, err := serializationService(root).PlanInvocation(context.Background(), InvocationInput{
		Server: "p-test", Service: "com.x.api.FileSvc", Method: "getFiles",
		NamedArguments: map[string]interface{}{"fileIds": []interface{}{json.Number("9007199254740993")}},
	})
	if err != nil {
		t.Fatalf("PlanInvocation: %v", err)
	}
	if !plan.Serialization.IsJSON() {
		t.Fatalf("plan is not JSON: %+v", plan.Serialization)
	}
	plan.Endpoint.Address = addr
	plan.Timeout = 2 * time.Second
	return plan
}

func TestExecuteJSONKeepsBusinessTreeAndReportsSerialization(t *testing.T) {
	body := `{"code":0,"data":[{"fileId":9007199254740993,"fields":{"items":[1]},"entries":{"a":1}}]}`
	addr, got := boltReplyServer(t, true, 12, 0, body)
	plan := jsonPlan(t, addr)
	plan.Assertions = nil
	exec := New(fakeStore{}).ExecuteInvocation(context.Background(), plan)
	if !exec.OK {
		t.Fatalf("exec = %+v", exec)
	}
	req := <-got
	if req[0][0] != 12 || string(req[1]) != "[9007199254740993]" {
		t.Errorf("request codec/body = %d %s", req[0][0], req[1])
	}
	data := exec.Data["result"].(map[string]interface{})["data"].([]interface{})[0].(map[string]interface{})
	if data["fileId"] != json.Number("9007199254740993") {
		t.Errorf("fileId = %#v", data["fileId"])
	}
	fields, ok := data["fields"].(map[string]interface{})
	if !ok || fields["items"] == nil {
		t.Errorf("business key fields rewritten: %#v", data)
	}
	if _, ok := data["entries"].(map[string]interface{}); !ok {
		t.Errorf("business key entries rewritten: %#v", data)
	}
	meta := exec.Meta["serialization"].(map[string]interface{})
	if meta["serializeType"] != "json" || meta["serializeTypeSource"] != "declaration" || meta["sent"] != true || meta["responseCodec"] != byte(12) || meta["traceId"] == "" {
		t.Errorf("meta.serialization = %+v", meta)
	}
}

func TestExecuteJSONAssertionsCompareExactNumbers(t *testing.T) {
	addr, _ := boltReplyServer(t, true, 12, 0, `{"data":[{"fileId":9007199254740993}]}`)
	plan := jsonPlan(t, addr)
	eq := json.Number("9007199254740993")
	plan.Assertions = append(plan.Assertions, presentation.Assertion{Path: "$.data.0.fileId", Equals: eq})
	exec := New(fakeStore{}).ExecuteInvocation(context.Background(), plan)
	if !exec.OK {
		t.Fatalf("exec = %+v data=%+v", exec, exec.Data)
	}
}

func TestExecuteFailureReportsExecutionState(t *testing.T) {
	addr, _ := boltReplyServer(t, false, 0, 0, "")
	plan := jsonPlan(t, addr)
	exec := New(fakeStore{}).ExecuteInvocation(context.Background(), plan)
	if exec.OK || exec.Error == nil {
		t.Fatalf("exec = %+v", exec)
	}
	d := exec.Error.Details
	if d["executionState"] != ExecutionStateUnknown || d["retrySafe"] != false || d["boltRequestId"] == nil {
		t.Errorf("details = %+v", d)
	}
	rendered := RenderExecution(exec)
	if !strings.Contains(rendered.Error.Recovery, "do not re-send it automatically") {
		t.Errorf("recovery = %q", rendered.Error.Recovery)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := ln.Addr().String()
	_ = ln.Close()
	plan.Endpoint.Address = closed
	exec = New(fakeStore{}).ExecuteInvocation(context.Background(), plan)
	if exec.Code != CodeConnectFailed || exec.Error.Details["executionState"] != ExecutionStateNotSent || exec.Error.Details["retrySafe"] != true {
		t.Errorf("dial failure = %s %+v", exec.Code, exec.Error.Details)
	}
	if rendered := RenderExecution(exec); strings.Contains(rendered.Error.Recovery, "re-send") {
		t.Errorf("not-sent recovery warns about resending: %q", rendered.Error.Recovery)
	}
}

func TestExecuteJSONRemoteErrorHeader(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		fixed := make([]byte, 22)
		if _, err := io.ReadFull(conn, fixed); err != nil {
			return
		}
		n := int(binary.BigEndian.Uint16(fixed[14:16])) + int(binary.BigEndian.Uint16(fixed[16:18])) + int(binary.BigEndian.Uint32(fixed[18:22]))
		if _, err := io.CopyN(io.Discard, conn, int64(n)); err != nil {
			return
		}
		header := sized("sofa_head_response_error") + sized("true")
		body := `"biz failed"`
		out := make([]byte, 20)
		out[0], out[1] = 1, 0
		binary.BigEndian.PutUint16(out[2:4], 2)
		out[4] = 1
		copy(out[5:9], fixed[5:9])
		out[9] = 12
		binary.BigEndian.PutUint16(out[14:16], uint16(len(header)))
		binary.BigEndian.PutUint32(out[16:20], uint32(len(body)))
		_, _ = conn.Write([]byte(string(out) + header + body))
	}()
	plan := jsonPlan(t, ln.Addr().String())
	exec := New(fakeStore{}).ExecuteInvocation(context.Background(), plan)
	if exec.OK || exec.Code != CodeInvokeFailed || exec.Error.Message != "biz failed" || exec.Error.Details["executionState"] != ExecutionStateUnknown {
		t.Fatalf("exec = %+v", exec)
	}
}

func sized(s string) string {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], uint32(len(s)))
	return string(b[:]) + s
}
