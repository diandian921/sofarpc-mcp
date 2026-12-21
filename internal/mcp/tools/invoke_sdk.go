package tools

import (
	"context"
	"io"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/diandian921/sofarpc-mcp/internal/app"
)

// AddInvoke registers sofarpc_invoke. SDK-native replacement for InvokeTool. The
// shared adaptTool decodes arguments with UseNumber + DisallowUnknownFields, so Java
// long values keep full precision and a missing service/method (or any unknown
// argument) is handled by the handler with friendly recovery hints — mirroring the
// legacy framework rather than the SDK's generic schema validation.
func AddInvoke(srv *mcpsdk.Server, appSvc *app.Service, stderr io.Writer) {
	srv.AddTool(&mcpsdk.Tool{
		Name:         "sofarpc_invoke",
		Title:        "SofaRPC Invoke",
		Description:  invokeDescription,
		Annotations:  &mcpsdk.ToolAnnotations{DestructiveHint: boolPtr(true), OpenWorldHint: boolPtr(true)},
		InputSchema:  invokeInputSchema,
		OutputSchema: invokeOutputSchema,
	}, adaptTool(stderr, func(ctx context.Context, req *mcpsdk.CallToolRequest, a InvokeArgs) (app.Result, string) {
		if bad, ok := a.validate(); !ok {
			return bad, ""
		}
		notifyProgress(ctx, req, "resolving plan", 0)
		plan, err := appSvc.PlanInvocation(ctx, a.toInput())
		if err != nil {
			return failureResult(err, app.CodeBadRequest), ""
		}
		notifyProgress(ctx, req, "plan resolved", 0.25)
		notifyProgress(ctx, req, "invoking remote method", 0.5)
		result := app.RenderExecution(appSvc.ExecuteInvocation(ctx, plan))
		result.RequestID = app.NewRequestID("invoke")
		if !result.OK {
			notifyProgress(ctx, req, result.Code, 1.0)
			return result, "Invoke returned " + result.Code + ". Check execution and business status separately."
		}
		notifyProgress(ctx, req, "response decoded", 0.8)
		notifyProgress(ctx, req, "done", 1.0)
		return result, "RPC response decoded. Check the business result against the method contract."
	}))
}

// AddInvokePlan registers sofarpc_invoke_plan: resolve and validate an invocation
// without sending a request. Read-only and idempotent. SDK-native replacement for
// InvokePlanTool.
func AddInvokePlan(srv *mcpsdk.Server, appSvc *app.Service, stderr io.Writer) {
	srv.AddTool(&mcpsdk.Tool{
		Name:         "sofarpc_invoke_plan",
		Title:        "SofaRPC Invoke Plan",
		Description:  "Local preview only. No request is sent and remote availability is unknown. Check data.plan.endpoint, signature, arguments, serializeType, serializeTypeSource and warnings. For JSON, jsonBody shows the request body. A real sofarpc_invoke rebuilds the plan. Only if requested, reuse the same explicit server, arguments and attachments.",
		Annotations:  &mcpsdk.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, DestructiveHint: boolPtr(false), OpenWorldHint: boolPtr(false)},
		InputSchema:  invokePlanInputSchema,
		OutputSchema: invokePlanOutputSchema,
	}, adaptTool(stderr, func(ctx context.Context, _ *mcpsdk.CallToolRequest, a InvokeArgs) (app.Result, string) {
		if bad, ok := a.validate(); !ok {
			return bad, ""
		}
		plan, err := appSvc.PlanInvocation(ctx, a.toInput())
		if err != nil {
			return failureResult(err, app.CodeBadRequest), ""
		}
		planData := publicPlanDisplay(plan)
		planData["requestId"] = app.NewRequestID("invoke")
		return okResult(map[string]interface{}{"dryRun": true, "plan": planData}), "Invoke plan resolved."
	}))
}
