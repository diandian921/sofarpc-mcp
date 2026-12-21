# SofaRPC MCP

[English](README.md) | [简体中文](README.zh-CN.md)

![SofaRPC MCP 封面，深蓝背景上的代码符号](docs/readme-cover.jpg)

面向 AI 智能体的 MCP-first SofaRPC 测试工具集。

单个 `sofarpc` 二进制完成所有事情：安装/诊断命令（`sofarpc ping`、`sofarpc project`、`sofarpc server` 等）以及 stdio MCP server（`sofarpc mcp`，由 host 启动）。调用路径使用纯 Go 直连 BOLT/Hessian2 运行时，不需要 Java 进程或 sidecar。所有真实调用都通过 `sofarpc_invoke` MCP 工具暴露，不提供 CLI 调用命令。

[调用链架构图](docs/readme-hero.zh-CN.svg)

## 安装后会有什么

```text
~/.sofarpc/                 (可用 SOFARPC_HOME 覆盖)
  bin/
    sofarpc
  config.json
  state/
    hosts.json
  cache/
    schema/
```

安装和升级会保留 `config.json` 和 schema cache。配套 Skill 存放在宿主的用户目录。运行时使用源码索引时，可能会刷新或清理过期的 schema cache 条目。

## 安装

推荐方式：一行命令完成安装，并注册到你的 host：

```bash
# macOS / Linux
curl -fsSL https://raw.githubusercontent.com/diandian921/sofarpc-mcp/main/scripts/install.sh | bash -s -- codex     # 或 claude / all
```

```powershell
# Windows
& ([scriptblock]::Create((iwr -useb https://raw.githubusercontent.com/diandian921/sofarpc-mcp/main/scripts/install.ps1))) codex
```

使用 `--version vX.Y.Z`（PowerShell 中为 `-Version vX.Y.Z`）可以固定版本。省略宿主名时，首次安装只放置程序，升级时会同时更新已托管的 Skill。默认通过 GitHub 的 `releases/latest` 跳转选择最新正式版。要安装首次支持无状态 MCP 的预发行版，请指定 `v0.1.2-beta.3`。下文的 Go 安装方式需要显式指定发布标签。

<details>
<summary>替代方式：使用 Go</summary>

```bash
go install github.com/diandian921/sofarpc-mcp/cmd/sofarpc@vX.Y.Z
# 使用刚安装好的二进制绝对路径（GOBIN，否则 GOPATH/bin）：
BIN="$(go env GOBIN)"; BIN="${BIN:-$(go env GOPATH)/bin}"
"$BIN/sofarpc" install codex     # 或 claude / all
```
</details>

<details>
<summary>替代方式：手动 release archive（离线）</summary>

```bash
tar -xzf sofarpc-vX.Y.Z-darwin-arm64.tar.gz
cd sofarpc-vX.Y.Z-darwin-arm64
./sofarpc install codex      # 或 claude / all
```

```powershell
Expand-Archive -Path sofarpc-vX.Y.Z-windows-amd64.zip -DestinationPath .
cd sofarpc-vX.Y.Z-windows-amd64
.\sofarpc.exe install codex
```
</details>

### 安装、升级和卸载

在解压后的版本目录中运行 `./sofarpc install codex`、`./sofarpc install claude` 或 `./sofarpc install all`。安装器会自检程序，通过宿主 CLI 注册 MCP，并自动安装该版本配套的用户级 `using-sofarpc`。完成后重启宿主。若安装目录未加入 `PATH`，请使用程序的完整路径。

```bash
./sofarpc install           # 在新版目录中执行，升级共享程序和所有已托管的 Skill
sofarpc doctor              # 检查本地 Skill 和冲突
sofarpc uninstall codex     # 只卸载 Codex 集成
sofarpc uninstall           # 卸载全部托管集成和共享程序
```

安装记录和文件摘要保存在 `$SOFARPC_HOME/state/hosts.json`，默认位置是 `~/.sofarpc/state/hosts.json`。升级只更新由安装器创建且未被改动的副本。手工修改、额外文件和外部副本都会保留。旧版迁移时先执行一次 `install <host>`。匹配的 Codex 和 Claude 用户级注册可以复用，归属仍为用户。无法核实旧注册时，先检查再替换程序。需要改用托管 Skill 时，将独立副本备份到扫描范围外，再次运行安装命令。卸载前会再次核对注册信息。其他托管宿主或复用的注册仍依赖共享程序时，会保留程序。Windows 上若提示旧程序仍占用文件，关闭旧 MCP 进程后重试。安装器会核对已记录的摘要再清理旧程序。配置和缓存始终保留。

### 防止意外降级

新版 `install` 和 `self-install` 默认拒绝用更旧或无法比较的版本覆盖现有程序。读取已安装版本失败也会停止。首次安装不受影响。已安装的是 Git describe 开发版时，仍可升级到高于其基准标签的正式版本。

安装旧程序时，用新版安装器的 `--from` 指定可信的本地可执行文件。安装器会执行该文件的 `version`。已托管宿主时，源程序还必须支持 `skill export`，以便安装它配套的 Skill。导出失败时会在替换前停止。直接运行旧安装器仍受旧逻辑控制。确认需要回退并备份原程序及配套 Skill 后，才加 `--allow-downgrade`。

```bash
./sofarpc self-install --from /path/to/old/sofarpc
# 明确回退时使用
./sofarpc self-install --from /path/to/old/sofarpc --allow-downgrade
```

构建完整平台矩阵的 release archives：

```bash
./scripts/package.sh
```

每个归档都包含对应平台的 `sofarpc` 二进制、`README.md`、`README.zh-CN.md`，以及 `docs/` 下的共用封面和中英文架构图。一个 `SHA256SUMS` 文件记录所有归档的校验和。从源码构建需要 Go 1.25+（MCP 层使用官方 `modelcontextprotocol/go-sdk`）。

## MCP 配置

不要手写 host 配置。通过 host 自己的 CLI 注册：

```bash
sofarpc setup claude          # 或: codex, 或: all
sofarpc setup all --dry-run   # 预览准确命令，不修改任何内容
```

`setup` 注册的是 `command = <root>/bin/sofarpc, args = ["mcp"]`（完全展开的绝对路径，绝不使用 `~`）。只有在 `SOFARPC_HOME` 非默认值时才会传递它，并且在修改 host 配置前会用 `sofarpc mcp --selftest` 验证二进制。

对于 Codex，`setup` 会读取 `mcp get --json`。当已注册的命令匹配、参数包含 `mcp`，且需要设置的 `SOFARPC_HOME` 也匹配时，会跳过注册。Claude 用户级 stdio 注册的程序、参数和安装目录一致时也会复用。替换冲突条目需要传 `--force`。

## 核对配套 Skill

在项目中用宿主实际配置的程序运行 `sofarpc doctor codex` 或 `sofarpc doctor claude`。报告会列出内置摘要、本地文件状态、托管情况，以及项目、上级目录（到 Git 根目录为止）和用户目录中发现的其他副本。发现不匹配时退出码为 1。此检查无法确认运行中的会话实际读取了哪些文件。

Codex 默认安装到 `~/.agents/skills`，自定义配置时使用 `$CODEX_HOME/skills`。Claude Code 使用 `~/.claude/skills` 或 `$CLAUDE_CONFIG_DIR/skills`。如果其他位置已有同名副本，安装器会提示并跳过重复创建。自行移动旧文件前请先核对差异。解决冲突后重新执行 `install <host>` 可补齐缺失的副本。

需要手动暂存时，`sofarpc skill export --root DIR` 仅在缺失时创建副本，不会接管该文件。保留只读的 `skill check [--root DIR]` 供制品校验使用。高级命令 `setup` 仅注册 MCP。

## MCP 工具

MCP 暴露面刻意保持小而面向工作流：

- `sofarpc_config_list`：从 `~/.sofarpc/config.json` 列出已配置项目和 server。
- `sofarpc_config_save_project` / `sofarpc_config_save_server`：新增或替换 project/server。
- `sofarpc_config_remove_project` / `sofarpc_config_remove_server`：删除 project/server（需要 `confirm=true`）。
- `sofarpc_resolve`：解析 project、server 和 endpoint，不访问网络。
- `sofarpc_probe`：探测已配置 server 或显式地址的 TCP 可达性。
- `sofarpc_describe`：搜索本地 Java 源码，或描述 service/method schema。
- `sofarpc_invoke_plan`：解析并校验一次调用（endpoint、参数类型），不发送请求。
- `sofarpc_invoke`：通过 direct BOLT 调用方法，序列化格式跟随服务本地的 `@SofaService` 声明（见 [JSON 服务](#json-服务)）。
- `sofarpc_doctor`：对 config、source schema 和 invoke 前置条件运行结构化诊断。

以 `--disable-config-write` 启动时，四个写配置工具不会注册。`sofarpc_probe` 和 `sofarpc_invoke` 仍可访问网络。

只做本地预览时，使用 `sofarpc_resolve`、`sofarpc_describe` 和 `sofarpc_invoke_plan`。`sofarpc_doctor` 可以检查本地配置和源码。这些工具都无法确认远端发布状态。`sofarpc_probe` 会发起 TCP 连接，成功只证明端口可达。

多环境下先用 `server` 或 `project` + `profile` 解析目标，核对 `data.endpoint.address`，再把 `data.server` 作为后续工具的 `server`。`sofarpc_describe` 不接受 `profile`。只传项目可能选中默认环境，目标不明确时先核实。正式调用会重新解析，配置或源码变更后请重新预览。

`sofarpc_invoke` 支持精确的底层参数：

```json
{
  "server": "user-test",
  "service": "com.example.UserService",
  "method": "getUser",
  "paramTypes": ["java.lang.String"],
  "orderedArguments": ["u001"],
  "attachments": {
    "traceId": "trace-001"
  }
}
```

当本地源码可以解析 method signature 时，也支持命名参数：

```json
{
  "server": "user-test",
  "service": "com.example.UserService",
  "method": "getUser",
  "arguments": {
    "userId": "u001"
  }
}
```

使用 `sofarpc_invoke_plan` 可以在不发送 SofaRPC 请求的情况下检查解析后的 endpoint、Java 参数类型、带类型的有序参数和规划 warning；它不会输出 BOLT/Hessian2 的 wire-level 字节。

### 判读调用结果

- 分别报告工具状态、断言和业务结果。`ok=true` 不能证明业务成功。对约定使用布尔型 `data.result.success` 的接口，显式 `false` 即失败，没有标志或类型不符时结果未知。其他接口按各自契约判断。
- Hessian2 回包若只在 `appResponse` 中携带异常对象而没有框架错误标志或消息，工具可能返回 `SUCCESS`。对照方法签名核对实际值，不要把异常对象当作预期的业务返回。
- `ASSERTION_FAILED` 表示已经收到回包。即使 `isError=true`，仍可核对 `data.assertions` 和 `data.result`。`resultPath` 会改变展示范围，子对象的成功标志可能与根对象无关。
- 需要解码后的完整结构时，在首次调用前设置 `rawResult=true`。不要为了补看字段重放写请求。参见 [Skill 中的判读示例](skills/using-sofarpc/SKILL.md)。

## 配置文件

`~/.sofarpc/config.json` 是稳定且用户可编辑的。当前 schema version 是 `2`。没有 `version` 的 v1 旧文件仍会按 version 1 读取；不支持的未来版本会以 `CONFIG_UNSUPPORTED_VERSION` 拒绝。

```json
{
  "version": 2,
  "defaults": {
    "protocol": "bolt",
    "timeoutMs": 5000,
    "appName": "sofarpc-agent",
    "attachments": {}
  },
  "projects": {
    "user": {
      "activeProfile": "test",
      "workspaceRoot": "/Users/me/workspace/user-service",
      "servicePrefixes": ["com.company.user."],
      "profiles": {
        "local": {
          "address": "127.0.0.1:12200"
        },
        "test": {
          "address": "10.0.0.1:12200"
        }
      }
    }
  }
}
```

`profiles` 是项目内的 Spring profile 风格 endpoint 选择。调用时可以传
`project` + `profile`；如果省略 `profile`，会使用该项目的
`activeProfile`。兼容用的 flat `servers` 视图仍会在内存中派生，名称为
`<project>-<profile>`（例如 `user-test`），所以已有的 `server` 参数仍能继续工作。

配置里的 `attachments` 是默认 SOFARPC request baggage（`rpc_req_baggage`）。
`sofarpc_invoke` / `sofarpc_invoke_plan` 的调用级 `attachments` 会叠加到默认值上，
且调用级同名 key 覆盖配置默认值。服务端可通过
`RpcInvokeContext.getContext().getRequestBaggage(key)` 读取。配置文件里的值会明文保存，
请按凭据对待。

## CLI

CLI 用于 setup 和诊断：

```bash
sofarpc project add user /Users/me/workspace/user-service --prefix com.company.user
sofarpc server add user-test 10.0.0.1:12200 --project user --profile test
sofarpc project list
sofarpc project list --json
sofarpc server list
sofarpc server list --json
```

`ping` 命令会输出和 MCP 工具相同的结构化 result contract。方法调用不是 CLI 命令，请使用 `sofarpc_invoke` MCP 工具（或用 `sofarpc_invoke_plan` 做无网络 dry run）。

## 本地源码 Schema

MCP server 只解析本地 Java 源码。它不会下载 Git repo、source jar、Maven 依赖，也不会加载项目 class。

扫描器会查找工作区根目录或嵌套模块中的 `src/main/java`，最深到 `workspaceRoot` 下第九级目录。如果 `workspaceRoot` 本身指向 `src/main/java`，扫描器会直接使用该目录。

忽略：

- `src/test/java`
- `target`
- `build`
- `.git`
- `.idea`
- `node_modules`

Schema cache 存储在 `~/.sofarpc/cache/schema/` 下，并通过源码内容 fingerprint 失效。超过 7 天未使用的 entry 可能被清理。

## 运行时边界

纯 Go 运行时覆盖 direct BOLT generic invocation，以及 DTO 风格请求/响应常用的 Hessian2 value shapes。声明的 Java 参数类型和 DTO field 类型会用于数值编码，因此 `Integer`、`Long`、`Double` 这类值不依赖 Go JSON number 的形态。当前 Java 兼容性状态可通过只读 resource `sofarpc://compatibility` 查看。

已知限制：

- 请求编码尚未实现 object reference preservation；循环 request value 会被拒绝。
- `java.util.Date` 请求值必须是 epoch millis 数字；日期/时间字符串会在 plan 阶段被拒绝，避免时区歧义。
- 缺少 source schema 的 enum payload，以及 provider-specific Hessian extensions 的 Go 请求编码，在广泛依赖前还需要更多兼容性工作。Schema 已知的 enum 参数和 DTO field 已覆盖 Hessian oracle tests。
- Hessian2 Map 的键在解码阶段转为字符串，`result` 和 `rawResult` 都使用字符串键。不同键转换为相同字符串时可能发生覆盖。

### JSON 服务

SOFARPC 服务端按请求帧里的编号选择解码器；`@SofaService` 上的 `serializeType` 是告诉消费方该用哪种格式。sofarpc 从已配置工程的源码里读这份声明并跟随它，调用方不能自己指定：

| 接口的本地声明 | 发送格式 |
|---|---|
| `bindingType = "bolt", serializeType = "json"`，且方法通过 JSON 准入 | JSON（编号 12） |
| `serializeType = "hessian"` 或 `"hessian2"` | Hessian2 |
| 没有声明，或 BOLT 绑定没写 `serializeType` | Hessian2（与原来一致） |
| 声明了 json 但方法未通过准入，或声明冲突、用了常量、带 `uniqueId`、格式不支持 | Hessian2，并附提示说明声明位置和原因 |

只读取直接写在具体实现类上的 `@SofaService`；XML 发布、继承来的注解、`@Bean` 工厂方法都不读。`sofarpc_describe` 会显示匹配到的声明（`description.publish`），`sofarpc_invoke_plan` 显示 `serializeType`、`serializeTypeSource`，JSON 时还给出将发送的 `jsonBody`，每次调用结果都带 `meta.serialization`。

JSON 按方法名分派，并按声明的泛型类型绑定参数，所以只有满足以下条件的方法才会用 JSON：在接口及其父接口里只有这一个同名方法、返回值不是 `void`、每个参数类型都能确定地绑定。`Object`、`Serializable`、裸集合、通配符、类型变量、抽象类或接口类型的 DTO、父类没有本地源码的 DTO、会改变绑定方式的 Jackson 注解，都会让方法继续走 Hessian2。字段名按调用方写的原样发送；服务端 Jackson 默认还会对类型不符的值做宽松转换（比如小数给整数会被截断），发送前请核对 `jsonBody`。声明为 `BigDecimal` 的参数和字段，数字会自动按十进制字符串发送（`1234567890.12345678` 发成 `"1234567890.12345678"`），因为服务端会把带小数点的数字先读成双精度浮点数，多出的位数会被四舍五入。

JSON 结果就是业务 JSON 原样：数字保持完整精度，`fields`、`items` 这类键不会被改写。远端报错时只保留错误消息。

两种格式下，传输层在首次尝试写出前失败时，`error.details.executionState` 为 `"notSent"`。尝试写出后传输或解码失败时，该字段为 `"unknown"`，`retrySafe` 为 `false`。sofarpc 不会自动重发。重新调用前请先用可用的 `error.details.boltRequestId` 或 `meta.serialization.traceId` 核对服务端记录。

## 安全边界

`sofarpc mcp` 是本地开发工具。把 stdout 视为 JSON-RPC 协议流；诊断和未来日志必须写入 stderr。`sofarpc_probe` 可以为诊断拨打显式地址，因此面对不可信的 agent input 时，优先使用已配置 server。

JSON-RPC 协议层使用官方 `modelcontextprotocol/go-sdk`(stdio 传输、生命周期、分帧、取消)。handler panic 时,client 只会收到固定的 `internal error` 信息和 `errorId`;详细信息和 stack 会以该 id 写入 stderr。

## MCP 兼容性

`sofarpc mcp` 通过 stdio 支持两种 MCP 生命周期。无状态协议从 `v0.1.2-beta.3` 开始支持。

**无状态 MCP（`2026-07-28`）。** 启动 `sofarpc mcp`，将每条 JSON-RPC 消息作为一行写入 stdin，并以换行符结束。跳过 `initialize` 和 `notifications/initialized`。每个请求都要在 `params._meta` 中携带 `io.modelcontextprotocol/protocolVersion` 和 `io.modelcontextprotocol/clientCapabilities`。没有客户端能力需要声明时，填 `{}`。也可以通过 `io.modelcontextprotocol/clientInfo` 提供客户端信息。

用相同的元数据调用 `server/discover`，可以查询支持的协议版本和服务端能力。如果已知服务端支持 `2026-07-28`，可以直接把 `tools/list` 作为首个请求发送。 [MCP 发现规范](https://modelcontextprotocol.io/specification/2026-07-28/server/discover)

```json
{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}}}
```

**旧版 MCP（`2025-11-25` 及更早版本）。** 服务端仍可通过旧握手协商 `2025-11-25`、`2025-06-18`、`2025-03-26` 和 `2024-11-05`。先发送带协议版本的 `initialize`，收到响应后发送 `notifications/initialized`，再调用工具。通过 `initialize` 请求不支持的版本时，服务端会在响应中返回 `2025-11-25`。

如果首个请求是未携带无状态协议元数据的 `tools/list`，当前 Go SDK 会拒绝该请求，JSON-RPC `error.code` 为 `0`，错误消息为 `method "tools/list" is invalid during session initialization`。

服务端声明的能力包括 `tools`（静态列表）、`prompts` 和 `resources`。诊断信息写入 stderr。SDK 会将 `notifications/cancelled` 传递到请求处理器的上下文。客户端提供 `params._meta.progressToken` 时，`sofarpc_invoke`、`sofarpc_doctor` 和 `sofarpc_describe` 会发出 `notifications/progress`。请使用 JSON 字符串或整数作为 token。

每个工具的 `outputSchema` 描述其 `data` 结构。较小的结果会以同一份 JSON 镜像到 `text` content block。超过 32 KiB 时，完整信封仍在 `structuredContent` 中，text block 会改为提示。响应的 `_meta` 总是包含 `elapsedMs`，并在有值时包含 `summary` 和 `requestId`。

输入和输出 schema 为 host 和 LLM 提供参考。工具处理器通过 `app.Result` 信封返回参数或业务校验失败（`isError` 以及 `nextTool` / `recovery` 恢复信息）。例如，`tools/call` 的工具参数中包含未知字段时，会收到 invalid-arguments 信封。`tools/call` 的协议参数无效或工具名称未知时，会收到 JSON-RPC 错误。`sofarpc_invoke` 只接受声明的 `paramTypes` / `orderedArguments`（原 `types` / `args` 别名已移除）。

`prompts` capability 声明了一个用户可选的工作流 `sofarpc.invoke_workflow`（host 把它作为 slash command 或模板展示，**绝不自动执行**）。给定 `intent`（以及可选的 `server`/`project`/`service`/`method`/`serviceQuery`），它渲染出推荐的 resolve → describe → invoke_plan → invoke 流程和失败恢复契约。

`resources` capability 暴露两个只读 resource:`sofarpc://compatibility` —— Java/Hessian2 类型支持矩阵(JSON),以及 `skill://using-sofarpc/SKILL.md` —— 随二进制自带的 agent skill。config 文件本身有意**不**作为 resource 暴露,因为它可能带凭据 attachments。

服务端声明 MCP Skills 扩展（`io.modelcontextprotocol/skills`），并响应 `skills/list` 和 `skills/get`。资源可见不代表宿主会自动读取。参见[核对配套 Skill](#核对配套-skill)，避免同一宿主重复加载。

写配置工具(`sofarpc_config_save_*`)支持 `dryRun: true`:校验并预览条目,但不写 `config.json`。attachment 的值原样存进本地 config(请按凭据对待),在工具 / resource 输出里始终脱敏。用 `--disable-config-write` 启动可去掉这四个写配置工具。

不支持（也有意不声明）：`roots`、`sampling`、`elicitation`。

## 故障排查

- `CONFIG_INVALID`：修复 `~/.sofarpc/config.json`；工具不会覆盖损坏的 JSON。
- `CONFIG_UNSUPPORTED_VERSION`：config 文件由较新的不受支持版本写入。
- `CONNECT_FAILED`：检查已配置 server 地址和网络路由。
- `RPC_TIMEOUT` 时先核对 `error.details.executionState`。若为 `unknown`，或旧版本缺少状态且无法排除已发送，先查业务记录，避免自动重发。
- unresolved external DTO fields：本地源码解析看不到外部 jar parent。仍可使用精确的 `paramTypes + orderedArguments`。

## 测试

CI 和发布任务在 Linux、macOS、Windows 的 amd64 和 arm64 上分别执行构建、MCP 自检、`go vet`、Go 测试和 BOLT 对照测试。Go 1.25 的 Windows ARM64 目标使用普通测试，其余五组启用 `-race`。在仓库根目录运行本机测试：

```bash
go test ./...
```

部分测试需要绑定 `127.0.0.1`。安装 `jq` 后，`go test ./skills` 会直接运行内置 Skill 的业务判读示例，缺少 `jq` 时跳过该项。

Windows 上缺少创建符号链接的权限，或 Wine 报告创建成功但链接不存在时，本地测试会标明跳过的用例。CI 设置 `SOFARPC_REQUIRE_SYMLINKS=1`，此时无法创建链接会导致测试失败。要在 Windows 的 PowerShell 中复验链接保护、离线安装包校验和自卸载，请运行：

```powershell
$env:SOFARPC_REQUIRE_SYMLINKS = "1"
go test -count=1 -v ./internal/cli
pwsh -NoProfile -File ./scripts/test-install.ps1
```

在没有 Go 的 Windows 测试环境中，可追加 `-PrebuiltBinary .\sofarpc.exe -ExpectedArch arm64` 使用可信的交叉编译程序。x64 环境改用 `amd64`。脚本在临时目录构造测试包，替代网络下载，核对安装器请求的架构、错误校验和拦截、安装文件摘要、MCP 自检和卸载清理。

### 发布制品检查

Linux CI 要求安装 `jq`，以确保实际运行 Skill 中的业务判读示例。常规 Go 测试也覆盖双环境预览和 MCP Skill 资源。CI 和发布任务都校验六种平台组合的压缩包及 MCPB。发布任务在六组平台测试全部通过后才打包上传。

在 macOS 或 Linux 仓库根目录运行以下命令可在空目录中复验本次构建。验证脚本依赖 Python 3.9+ 和 Go，会执行本机平台的程序，仅用于可信的本地构建。

```bash
export VERSION=v0.0.0-test MCPB_VERSION=0.0.0-test
export DIST_ROOT="$(mktemp -d)"
DIST_DIR="$DIST_ROOT" bash scripts/package.sh
bash scripts/build-mcpb.sh
python3 scripts/verify-release.py
```

检查涵盖上传清单、SHA256SUMS、MCPB 启动命令、两种包内程序是否相同、平台、版本和内置 Skill 正文。本机程序还会执行 `skill check` 和 `mcp --selftest`。发布时另行记录 JVM 对照、宿主实际读取和部署验证范围。

### 真实兼容性 oracle（pre-release gate）

手写 Hessian2/BOLT codec 会用真实 oracle 校验：一个运行 alipay Hessian library 的 JVM，以及官方 `sofa-bolt-go` library。BOLT oracle 位于独立的 `oracletest/` module（自带 `go.mod`，让 sofa-bolt-go 依赖树不进主 module），并同时在 CI 中运行。发布前运行完整 gate：

```bash
bash scripts/oracle-gate.sh
```

它会运行两个 oracle，并且关键点是：把 **skipped** oracle 当成失败处理。Hessian oracle 在 JVM 或 alipay Hessian jar（`~/.m2`）缺失时会 `t.Skip()`，而被 skip 的 Go test 仍会 exit 0，这会造成假通过。gate 会明确失败，所以绿色结果一定表示 codec 真的被检查过。

Hessian oracle 不进入 CI（alipay Hessian jar 是内部 artifact，不在 public Maven）。如果想直接运行底层命令：

```bash
go test ./internal/direct -tags hessian_oracle    # Go<->Java Hessian contract + golden bytes == real Java
go -C oracletest test -tags bolt_oracle ./...     # BOLT framing vs official sofa-bolt-go
```
