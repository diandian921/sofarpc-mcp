package tools

import (
	"context"
	"fmt"
	"strings"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const invokeWorkflowPromptName = "sofarpc.invoke_workflow"

// AddInvokeWorkflowPrompt registers the sofarpc.invoke_workflow prompt: a user-selected
// workflow template (offered by the host as a slash command / template, never auto-run)
// that walks an agent through the recommended resolve -> describe -> invoke_plan ->
// invoke path, including the machine-readable failure-recovery contract. Registering it
// also turns on the server's prompts capability.
func AddInvokeWorkflowPrompt(srv *mcpsdk.Server) {
	srv.AddPrompt(&mcpsdk.Prompt{
		Name:        invokeWorkflowPromptName,
		Title:       "SofaRPC Invoke Workflow",
		Description: "Guided workflow for one SOFARPC generic invocation: resolve, describe, plan, invoke, recover.",
		Arguments: []*mcpsdk.PromptArgument{
			{Name: "intent", Description: "What the user wants to call or verify.", Required: true},
			{Name: "server", Description: "Optional configured server name."},
			{Name: "project", Description: "Optional configured project name."},
			{Name: "serviceQuery", Description: "Optional natural-language hint to search for the service."},
			{Name: "service", Description: "Optional service interface FQN, if already known."},
			{Name: "method", Description: "Optional method name, if already known."},
		},
	}, func(_ context.Context, req *mcpsdk.GetPromptRequest) (*mcpsdk.GetPromptResult, error) {
		args := map[string]string{}
		if req.Params != nil {
			args = req.Params.Arguments
		}
		return &mcpsdk.GetPromptResult{
			Description: "Recommended SOFARPC invocation workflow.",
			Messages: []*mcpsdk.PromptMessage{
				{Role: "user", Content: &mcpsdk.TextContent{Text: invokeWorkflowText(args)}},
			},
		}, nil
	})
}

// invokeWorkflowText renders the workflow message, folding any supplied known context
// (server/project/service/method) and the search hint into the recommended steps.
func invokeWorkflowText(args map[string]string) string {
	var b strings.Builder
	b.WriteString("You are helping the user make one SOFARPC generic invocation.\n\n")

	intent := args["intent"]
	if intent == "" {
		intent = "(not provided — ask the user what they want to call or verify)"
	}
	fmt.Fprintf(&b, "User intent: %s\n", intent)
	for _, kv := range []struct{ key, label string }{
		{"server", "Target server"},
		{"project", "Project"},
		{"service", "Service FQN"},
		{"method", "Method"},
	} {
		if v := args[kv.key]; v != "" {
			fmt.Fprintf(&b, "%s: %s\n", kv.label, v)
		}
	}

	serviceQuery := args["serviceQuery"]
	if serviceQuery == "" {
		serviceQuery = "the intent above"
	}

	b.WriteString("\nSteps:\n")
	b.WriteString("1. Call sofarpc_resolve with the intended server or project and profile. Project alone may use activeProfile. Check data.endpoint and reuse data.server as server in the steps below. Stop if the target is unclear.\n")
	fmt.Fprintf(&b, "2. Search local Java source with sofarpc_describe (query=%q) if the service FQN is unknown. Use server, omit profile.\n", serviceQuery)
	b.WriteString("3. Describe the service and method for parameter types and DTO fields. Without source, obtain the exact signature from the interface owner.\n")
	b.WriteString("4. Use sofarpc_invoke_plan locally. Check the target, arguments, attachments and serialization warnings. For a preview, stop here. Neither this plan nor a TCP-only sofarpc_probe verifies service availability.\n")
	b.WriteString("5. Only for a requested real call, use sofarpc_invoke with the same server and inputs. It resolves again. If configuration or sources changed, preview again first.\n")
	b.WriteString("6. Report tool status, assertions and business outcome separately. ASSERTION_FAILED still has a response. Use the method contract and report unknown if the required fields are missing or hidden by resultPath.\n")
	b.WriteString("7. Inspect structuredContent.error.nextTool and error.recovery. If executionState is unknown or sending is uncertain, check logs or business records first. Never resend automatically.\n")
	return b.String()
}
