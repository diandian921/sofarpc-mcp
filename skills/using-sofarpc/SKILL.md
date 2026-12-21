---
name: using-sofarpc
description: Use for SofaRPC or Java Facade requests, including local previews, project/profile/server selection, signatures, payloads, business results, BOLT errors and any sofarpc_* tool. 适用于 SOFARPC 接口查询、跨环境选址、只做本地预览、核对请求正文、真实调用和业务结果判读。
---

# Using SofaRPC

先确认用户要查看签名、预览请求、排查连通性，还是执行真实调用。**只要求预览时，停在本地，不调用 `sofarpc_probe` 或 `sofarpc_invoke`。** 以当前会话实际提供的工具、参数和返回字段为准。关闭配置写入的 `--disable-config-write` 仍允许探测和调用。

## 选定环境，再准备请求

1. 用 `sofarpc_resolve` 解析指定的 `server` 或 `project` + `profile`。检查 `data.project`、`data.profile` 和 `data.endpoint.address`。多环境下仅传项目可能选中 `activeProfile`。如果没有选出目标或与用户意图不符，先用 `sofarpc_config_list` 查候选，仍有歧义就停下确认。
2. 将返回的 **`data.server` 作为后续工具的 `server`**。不要按名称拼接或退回仅传项目。例如从 `demo` + `green` 解析出 `demo-green` 后，描述、预览和调用都显式传 `server="demo-green"`。
3. 用 `sofarpc_describe` 查本地 Java 源码。未知接口全名时先传 `query` 搜索，再用 `service` 和可选的 `method` 核对签名、参数名和 DTO。目标字段支持 `project`、`server`，不传 `profile`。示例值只是占位符。
4. 首次调用或参数复杂时先用 `sofarpc_invoke_plan`。核对 `data.plan` 中的 server、profile、endpoint、paramTypes、orderedArguments、序列化选择和警告。它在本地生成计划，既不发包，也无法发现远程 provider 或反查远端签名。
5. 仅在用户要求真实调用且目标、参数都已核实时使用 `sofarpc_invoke`，沿用同一 server、参数和 attachments。执行会重新生成计划，预览不会锁定地址或源码。配置、源码或输入有变化时先重新解析并预览。

配置 v2 的首个 profile 默认成为 activeProfile。以后新增 profile 通常不切换默认值。看保存结果的 `activeProfile` 和 `warning`。只为本次调用选环境时不要改配置。确需更改默认环境时使用 `sofarpc project use <project> <profile>` 或保存时显式指定 `setActive=true`。

## 本地诊断与网络证据

- `sofarpc_doctor` 检查本地配置、目标选择和源码索引，查看 `data.checks` 的失败和跳过项。首次扫描可能较慢，源码变化会触发索引更新，无需预热 daemon。
- 找不到接口、方法或 DTO 字段时，先检查 workspaceRoot、servicePrefixes、源码版本和外部父类。缺源码时从接口契约或提供方取得准确签名，不能靠本地预览猜签名。
- 需要且允许网络诊断时才用 `sofarpc_probe` 或 CLI `ping`。成功只证明 TCP 端口可达，不做 BOLT 握手，不能确认 SOFA 进程、接口发布或业务执行。`service` 仅用于标记。显式 `address` 会绕过配置选址，使用已解析的 server 时不要传 address。
- 遇到 `no provider`，核对选中的环境、地址、接口全名和实际发布记录。本地源码和 TCP 探测都不能证明该实例已发布目标接口。

## 参数和请求上下文

能解析签名时优先按参数名传普通 JSON `arguments`。重载或缺源码且已知准确签名时用 `paramTypes` + `orderedArguments`，不要混用两种参数形式。下例为虚构的预览输入。

```json
{
  "server": "demo-green",
  "service": "example.UserService",
  "method": "find",
  "arguments": {"id": "42"},
  "attachments": {"traceId": "trace-001", "tenant": "green"}
}
```

`attachments` 为字符串键值的 SOFARPC request baggage，服务端可用 `RpcInvokeContext.getContext().getRequestBaggage(key)` 读取。调用级同名键覆盖 server/profile 默认值。临时租户、灰度标记、traceId 和 requestId 仅随本次预览和调用传入。配置明文保存，只放稳定默认值。预览中附件值已脱敏，不能据此核实真实值。

## 按实际版本核对序列化

- v0.1.2-beta.3 走 Hessian2，没有 beta.4 的自动 JSON 选择和预览字段。缺少版本证据时按当前工具输出说明已知能力。
- v0.1.2-beta.4 读取本地实现类直接声明的 `@SofaService` BOLT 绑定。声明 JSON 且通过方法准入时用 JSON，其余走 Hessian2。看 `data.description.publish`、`data.plan.serializeType`、`serializeTypeSource`、`warnings` 和实际调用的 `meta.serialization`。不传自定义格式参数，不自动换格式重发。
- 重载、void、裸集合或缺少父类源码等可能触发 `SERIALIZATION_JSON_NOT_ADMITTED`。核对回退原因。即使业务已执行，Hessian2 回包也可能因对象类型限制而失败。
- JSON 调用先核对 `data.plan.jsonBody` 的字段和类型。声明为 BigDecimal 的数字按十进制字符串发送，浮点数仍按数字发送。服务端可能做宽松类型转换。JSON 返回保留业务键，远端异常可能只有消息。

## 分开报告工具、执行和业务结果

先读 MCP 的 `isError` 和 `structuredContent` 中的 `ok`、`code`、`error`。没有工具结果时保留协议错误或取消信息。工具成功不代表业务成功，错误文案缺失也不能推断成功。

- `ASSERTION_FAILED` 表示已经收到回包。单独报告断言失败，查看 `data.assertions` 及 `data.result` 判断业务结果，不能为取更多字段重复执行写操作。
- `resultPath` 可能隐藏根级标志。检查 `data.resultPathMatched` 和 `data.resultTruncated`，不能把子对象的标志当成整个调用的结果。需要根级标志时，在首次请求前保留它或为它设置断言。
- 按接口契约解释业务返回。仅对根对象使用布尔型 `success` 的接口，显式 false 即失败，缺失、类型不符或证据不足为未知。其他接口按各自契约判定。

以下 jq 过滤器只输出**业务状态**。输入为 `sofarpc_invoke` 的 `structuredContent`，可将过滤器保存为 `status.jq` 并执行 `jq -r -f status.jq response.json`。读取输出的 success、failure 或 unknown，不能把 jq 的退出码当成业务结果。

```jq
if (.ok == true or (.ok == false and .code == "ASSERTION_FAILED"))
   and (.data | type == "object")
   and (.data | has("resultPathMatched") | not)
   and (.data.result | type == "object")
then
  if .data.result.success == true then "success"
  elif .data.result.success == false then "failure"
  else "unknown" end
else "unknown" end
```

## 调用失败后的处理

1. 查看 `error.details.executionState`。当值为 `notSent` 时，传输层尚未尝试写出。修正配置或输入后先重新预览。
2. 值为 `unknown`、旧版缺少状态且无法排除已发送、超时或取消后没有完整结果时，**不要自动重发**。用可用的 `error.details.boltRequestId`、`meta.serialization.traceId`、业务流水号核对服务端日志或业务记录。无法核实时明确报告执行状态未知。
3. `error.nextTool` 和 `error.recovery` 是诊断建议。根据用户允许的范围选择本地检查或网络诊断。写入和其他有副作用的操作需先核对执行记录与幂等性。
