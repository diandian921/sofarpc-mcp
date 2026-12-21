package mcp

import (
	"fmt"
	"io"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/diandian921/sofarpc-mcp/internal/app"
	"github.com/diandian921/sofarpc-mcp/internal/mcp/tools"
	"github.com/diandian921/sofarpc-mcp/internal/presentation"
)

// serverInstructions is the server-level guidance returned to the client at
// initialize.
var serverInstructions = "Run sofarpc_resolve before sofarpc_invoke. Confirm the intended endpoint and reuse data.server as server across tools. " +
	"Use sofarpc_describe (query or service, no profile) for local Java signatures and sofarpc_doctor for local checks. " +
	"sofarpc_invoke_plan is a local preview. For preview-only tasks stop there. sofarpc_probe tests TCP only. " +
	"Invoke only when requested. Judge business success by the method contract, separately from ok and assertions. " +
	"Read structuredContent.error.nextTool and error.recovery as guidance. If executionState is unknown or sending is uncertain, never resend automatically. " +
	fmt.Sprintf("resultPath returns a subtree and may hide status fields. Arrays over %d items get a $truncated marker.", presentation.MaxArrayItems)

// newSDKServer builds the MCP server backed by the official modelcontextprotocol
// go-sdk: the migration target that replaces the self-written proto / server
// framework. writeEnabled mirrors the legacy DisableConfigWrite gating — the four
// config-write tools are omitted (so they vanish from tools/list) when it is false.
//
// Registration order matches the legacy toolRegistry so tools/list is unchanged.
// Run/SelfTest cut over to this server in a later step, after which the old layers
// are removed.
func newSDKServer(appSvc *app.Service, version string, writeEnabled bool, stderr io.Writer) *mcpsdk.Server {
	// Only the extension is declared explicitly; tools, prompts and resources are
	// inferred from what gets registered. Logging is not advertised: the server sends
	// no log notifications, its diagnostics go to stderr.
	capabilities := &mcpsdk.ServerCapabilities{}
	capabilities.AddExtension(tools.SkillsExtensionName, nil)
	// Identity must match the legacy serverInfo so the initialize response does not
	// change: same Name/Title/Version. Implementation.Description is left unset; the
	// server description lives in the serverInstructions guidance instead.
	srv := mcpsdk.NewServer(
		&mcpsdk.Implementation{Name: "sofarpc-mcp", Title: "SofaRPC Direct Invoker", Version: version},
		&mcpsdk.ServerOptions{Instructions: serverInstructions, Capabilities: capabilities},
	)
	tools.AddResolve(srv, appSvc, stderr)
	tools.AddProbe(srv, appSvc, stderr)
	tools.AddDescribe(srv, appSvc, stderr)
	tools.AddDoctor(srv, appSvc, writeEnabled, stderr)
	tools.AddConfigList(srv, writeEnabled, stderr)
	tools.AddInvokePlan(srv, appSvc, stderr)
	tools.AddInvoke(srv, appSvc, stderr)
	if writeEnabled {
		tools.AddConfigSaveProject(srv, stderr)
		tools.AddConfigSaveServer(srv, stderr)
		tools.AddConfigRemoveProject(srv, stderr)
		tools.AddConfigRemoveServer(srv, stderr)
	}
	tools.AddInvokeWorkflowPrompt(srv)
	tools.AddCompatibilityResource(srv)
	tools.AddSkills(srv)
	return srv
}
