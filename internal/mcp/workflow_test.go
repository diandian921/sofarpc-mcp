package mcp

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/diandian921/sofarpc-mcp/internal/app"
	"github.com/diandian921/sofarpc-mcp/internal/appconfig"
)

// Attach the SDK client to the actual stdio entry point without opening a socket.
func TestStdioPreviewAcrossProfiles(t *testing.T) {
	home := t.TempDir()
	t.Setenv("SOFARPC_HOME", home)
	root := t.TempDir()
	dir := filepath.Join(root, "src", "main", "java", "example")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	source := "package example;\npublic interface UserService {\n String find(String id);\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "UserService.java"), []byte(source), 0644); err != nil {
		t.Fatal(err)
	}
	setDefault := func(active string) {
		t.Helper()
		cfg := appconfig.Config{Version: 2, Projects: map[string]appconfig.Project{
			"demo": {WorkspaceRoot: root, ActiveProfile: active, Profiles: map[string]appconfig.Profile{
				"blue":  {Address: "127.0.0.1:12001"},
				"green": {Address: "127.0.0.1:12002", Attachments: map[string]string{"env": "private-green"}},
			}},
		}}
		if err := appconfig.Save(filepath.Join(home, "config.json"), cfg); err != nil {
			t.Fatal(err)
		}
	}
	setDefault("blue")

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	host, peer := net.Pipe()
	defer host.Close()
	s := Server{Stdin: peer, Stdout: peer, DisableConfigWrite: true}
	done := make(chan int, 1)
	go func() {
		defer peer.Close()
		done <- s.Run()
	}()
	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "workflow", Version: "test"}, nil)
	cs, err := client.Connect(ctx, &mcpsdk.IOTransport{Reader: host, Writer: host}, nil)
	if err != nil {
		t.Fatal(err)
	}
	type response struct {
		OK   bool
		Code string
		Data struct {
			Project, Server string
			Endpoint        app.Endpoint
			DryRun          bool
			Plan            struct {
				Server, Profile string
				Endpoint        app.Endpoint
			}
		}
	}
	call := func(name string, args map[string]any, code string) response {
		t.Helper()
		result, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		body, err := json.Marshal(result)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(body), "private-") {
			t.Fatalf("%s leaked attachments", name)
		}
		var wire struct{ StructuredContent response }
		if err := json.Unmarshal(body, &wire); err != nil {
			t.Fatal(err)
		}
		r := wire.StructuredContent
		if r.Code != code || r.OK != (code == app.CodeSuccess) || r.OK == result.IsError {
			t.Fatalf("%s expected %s, got %s", name, code, body)
		}
		return r
	}

	const service = "example.UserService"
	target := call("sofarpc_resolve", map[string]any{"project": "demo", "profile": "green"}, app.CodeSuccess).Data
	if target.Server != "demo-green" || target.Endpoint.Address != "127.0.0.1:12002" {
		t.Fatalf("wrong resolved target: %+v", target)
	}
	desc := call("sofarpc_describe", map[string]any{"server": target.Server, "service": service}, app.CodeSuccess)
	if desc.Data.Project != "demo" {
		t.Fatalf("server did not select demo: %+v", desc)
	}
	call("sofarpc_describe", map[string]any{"project": "demo", "profile": "green", "service": service}, app.CodeBadRequest)
	args := map[string]any{
		"project": "demo", "service": service, "method": "find",
		"arguments":   map[string]string{"id": "42"},
		"attachments": map[string]string{"trace": "private-call"},
	}
	preview := func(want string) {
		t.Helper()
		data := call("sofarpc_invoke_plan", args, app.CodeSuccess).Data
		p := data.Plan
		if !data.DryRun || p.Server != "demo-"+want || p.Profile != want {
			t.Fatalf("expected %s preview, got %+v", want, data)
		}
		if want == "green" && (p.Endpoint.Address != target.Endpoint.Address ||
			p.Endpoint.Attachments["trace"] != "[redacted]" || p.Endpoint.Attachments["env"] != "[redacted]") {
			t.Fatalf("wrong endpoint or attachment keys: %+v", p.Endpoint)
		}
	}
	preview("blue")
	args["server"] = target.Server
	preview("green")
	args["profile"] = "blue"
	call("sofarpc_invoke_plan", args, app.CodeBadRequest)
	delete(args, "profile")
	setDefault("green")
	delete(args, "server")
	preview("green")
	args["server"] = target.Server
	setDefault("blue")
	preview("green")

	if err := cs.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("server exited with %d", code)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}
