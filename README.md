# SofaRPC MCP

[English](README.md) | [简体中文](README.zh-CN.md)

![SofaRPC MCP cover with a blue code symbol](docs/readme-cover.jpg)

MCP-first SofaRPC testing toolkit for agents.

A single binary `sofarpc` does everything: setup/diagnostic commands (`sofarpc ping`, `sofarpc project`, `sofarpc server`, ...) and the stdio MCP server (`sofarpc mcp`, which is what hosts launch). Invocation runs through a pure-Go direct BOLT/Hessian2 runtime; no Java process or sidecar is required. All invocation is exposed as the `sofarpc_invoke` MCP tool, not a CLI command.

[Architecture overview](docs/readme-hero.svg)

## What Gets Installed

```text
~/.sofarpc/                 (override with SOFARPC_HOME)
  bin/
    sofarpc
  config.json
  state/
    hosts.json
  cache/
    schema/
```

Installation and upgrades preserve `config.json` and the schema cache.
Managed Skills live in the host’s user directory. The runtime may
refresh or remove stale schema-cache entries as source indexes are used.

## Install

Recommended — one line, install and register with your host(s):

```bash
# macOS / Linux
curl -fsSL https://raw.githubusercontent.com/diandian921/sofarpc-mcp/main/scripts/install.sh | bash -s -- codex     # or claude / all
```

```powershell
# Windows
& ([scriptblock]::Create((iwr -useb https://raw.githubusercontent.com/diandian921/sofarpc-mcp/main/scripts/install.ps1))) codex
```

Pin a release with `--version vX.Y.Z` (`-Version vX.Y.Z` in PowerShell).
Without a host argument, a fresh install places just the binary. On upgrade,
the installer also refreshes previously managed Skills. By default, it follows GitHub's `releases/latest` redirect to
the latest stable release. To install the first prerelease with stateless
MCP support, pin `v0.1.2-beta.3`. The Go install alternative uses an explicit
release tag.

<details>
<summary>Alternative: with Go</summary>

```bash
go install github.com/diandian921/sofarpc-mcp/cmd/sofarpc@vX.Y.Z
# call the just-installed binary by absolute path (GOBIN, else GOPATH/bin):
BIN="$(go env GOBIN)"; BIN="${BIN:-$(go env GOPATH)/bin}"
"$BIN/sofarpc" install codex     # or claude / all
```
</details>

<details>
<summary>Alternative: manual release archive (offline)</summary>

```bash
tar -xzf sofarpc-vX.Y.Z-darwin-arm64.tar.gz
cd sofarpc-vX.Y.Z-darwin-arm64
./sofarpc install codex      # or claude / all
```

```powershell
Expand-Archive -Path sofarpc-vX.Y.Z-windows-amd64.zip -DestinationPath .
cd sofarpc-vX.Y.Z-windows-amd64
.\sofarpc.exe install codex
```
</details>

### Install, upgrade and uninstall

Run `./sofarpc install codex`, `./sofarpc install claude` or `./sofarpc install all` from the extracted release. The installer checks the binary, registers MCP through the host CLI and installs the bundled `using-sofarpc` Skill for that user. Restart the host after changes. Use the installed binary's full path if it is outside `PATH`.

```bash
./sofarpc install           # run from the new release to upgrade all managed Skills and the shared binary
sofarpc doctor              # inspect local Skills and conflicts
sofarpc uninstall codex     # remove only the Codex integration
sofarpc uninstall           # remove all managed integrations and the shared binary
```

The installer records ownership and file digests under `$SOFARPC_HOME/state/hosts.json` (default `~/.sofarpc/state/hosts.json`). Upgrades refresh only unchanged managed copies. Local edits, extra files and external Skills are preserved. When migrating, run `install <host>` once. Matching Codex and Claude user registrations stay under your control. If a legacy registration cannot be verified, review it before replacing the binary. Back up an independent Skill outside the discovery paths before re-running the installer to create a managed copy. Uninstall checks managed registrations before removing them and keeps the binary while another managed host or a reused registration needs it. On Windows, close any remaining old MCP processes if prompted, then retry. The installer checks the saved digest before deleting a previous executable. Configuration and cache remain in place.

### Downgrade protection

The new `install` and `self-install` commands block older or incomparable replacements and failed installed-version probes by default. Fresh installs still work. A release newer than an installed Git describe build's base tag may still replace that development build.

To install a legacy binary, use the new installer's `--from` with a trusted local executable. It runs the file's `version` command before copying. A managed installation also requires the source to support `skill export` so its matching Skill can be installed. If export fails, replacement stops. Running an old installer directly still uses its old rules. Back up the current binary and matching Skill before explicitly allowing a rollback.

```bash
./sofarpc self-install --from /path/to/old/sofarpc
# Only for an intentional rollback
./sofarpc self-install --from /path/to/old/sofarpc --allow-downgrade
```

Build release archives for the full platform matrix:

```bash
./scripts/package.sh
```

Each archive contains the platform `sofarpc` binary, `README.md`, and
`README.zh-CN.md`. The shared cover and both architecture diagrams are in
`docs/`. A single `SHA256SUMS` file covers all archives. Building from source
requires Go 1.25+ (the MCP layer uses the official `modelcontextprotocol/go-sdk`).

## MCP Configuration

Do not hand-write host config. Register with the host's own CLI via:

```bash
sofarpc setup claude          # or: codex, or: all
sofarpc setup all --dry-run   # preview the exact commands, mutate nothing
```

`setup` registers `command = <root>/bin/sofarpc, args = ["mcp"]` (fully
expanded absolute path, never `~`), propagates `SOFARPC_HOME` only when it
is non-default, and verifies the binary with `sofarpc mcp --selftest` before
touching host config. With Codex, `setup` reads `mcp get --json` and skips
registration when the command matches, the arguments contain `mcp`, and any
requested `SOFARPC_HOME` matches. Claude can reuse a user-level stdio registration when the command, arguments and installation directory match. Replacing a conflicting registration requires `--force`.

## Checking the bundled Skill

Run `sofarpc doctor codex` or `sofarpc doctor claude` from the project using the binary configured in that host. The report includes the embedded digest, local file status, ownership and other copies in the current project, its ancestors up to the Git root, and user locations. A mismatch exits 1. The check cannot confirm what a running session has read.

Codex installs to `~/.agents/skills` by default or a custom `$CODEX_HOME/skills`. Claude Code uses `~/.claude/skills` or `$CLAUDE_CONFIG_DIR/skills`. If another copy is visible, the installer warns and skips creating a duplicate. Review any differences before moving your own files. Re-run `install <host>` to fill a missing copy after resolving a conflict.

For manual staging, `sofarpc skill export --root DIR` creates a missing copy without taking ownership. The read-only `skill check [--root DIR]` remains available for release verification. Advanced `setup` commands register MCP only.

## MCP Tools

The MCP surface is intentionally small and workflow-oriented:

- `sofarpc_config_list`: list configured projects and servers from `~/.sofarpc/config.json`.
- `sofarpc_config_save_project` / `sofarpc_config_save_server`: add or replace a project/server.
- `sofarpc_config_remove_project` / `sofarpc_config_remove_server`: remove a project/server (requires `confirm=true`).
- `sofarpc_resolve`: resolve the project, server, and endpoint without touching the network.
- `sofarpc_probe`: probe TCP reachability for a configured server or explicit address.
- `sofarpc_describe`: search local Java source or describe a service/method schema.
- `sofarpc_invoke_plan`: resolve and validate an invocation (endpoint, argument types) without sending a request.
- `sofarpc_invoke`: invoke a method over direct BOLT. The wire format follows the service's local `@SofaService` declaration (see [JSON services](#json-services)).
- `sofarpc_doctor`: run structured diagnostics for config, source schema, and invoke prerequisites.

Starting with `--disable-config-write` removes the four config-write tools. Both `sofarpc_probe` and `sofarpc_invoke` can still access the network.

For a local preview, use `sofarpc_resolve`, `sofarpc_describe` and `sofarpc_invoke_plan`. Use `sofarpc_doctor` for local configuration and source checks. None can verify a remote deployment. `sofarpc_probe` opens a TCP connection and establishes only port reachability.

With multiple environments, resolve a `server` or a `project` and `profile`. Check `data.endpoint.address` and reuse `data.server` as `server` across tools. `sofarpc_describe` rejects `profile`. Project alone may select the default environment. Stop if the target is unclear. Invocation resolves again, so preview again after configuration or source changes.

`sofarpc_invoke` supports either exact low-level arguments:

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

or named arguments when local source can resolve the method signature:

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

Use `sofarpc_invoke_plan` to inspect the resolved endpoint, Java parameter
types, typed ordered arguments, and planning warnings without sending a
SofaRPC request. It does not emit wire-level BOLT/Hessian2 bytes.

### Reading invocation results

- Report tool status, assertions and business outcome separately. `ok=true` alone cannot establish business success. For methods that define a boolean `data.result.success`, explicit `false` means failure, while a missing or non-boolean flag means unknown. Use each method's own contract.
- A Hessian2 response with an exception object in `appResponse` and no framework error flag or message can return `SUCCESS`. Check the value against the expected return type before reporting an outcome.
- `ASSERTION_FAILED` means a response arrived. Check `data.assertions` and `data.result` even when `isError=true`. With `resultPath`, a nested status may have a different meaning from the root status.
- For the full decoded structure, set `rawResult=true` before the first call. Never repeat a write just to fetch more fields. See the [worked example in the Skill](skills/using-sofarpc/SKILL.md).

## Config File

`~/.sofarpc/config.json` is stable and user-editable. The current schema version
is `2`. Older v1 files without `version` are still read as version 1; unsupported
future versions are rejected with `CONFIG_UNSUPPORTED_VERSION`.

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

Profiles are project-scoped, Spring-style endpoint selections. Calls may pass
`project` + `profile`; when `profile` is omitted the project's `activeProfile`
is used. The legacy flat `servers` view is still available in memory, derived as
`<project>-<profile>` (for example `user-test`), so existing `server` arguments
continue to work.

Configured `attachments` are default SOFARPC request baggage (`rpc_req_baggage`).
Per-call `sofarpc_invoke` / `sofarpc_invoke_plan` `attachments` are merged on top
and override configured defaults. Provider code can read them with
`RpcInvokeContext.getContext().getRequestBaggage(key)`. Treat values stored in
local config as credentials.

## CLI

Use CLI for setup and diagnostics:

```bash
sofarpc project add user /Users/me/workspace/user-service --prefix com.company.user
sofarpc server add user-test 10.0.0.1:12200 --project user --profile test
sofarpc project list
sofarpc project list --json
sofarpc server list
sofarpc server list --json
```

The `ping` command emits the same structured result contract the MCP tools return. Method invocation is not a CLI command — use the `sofarpc_invoke` MCP tool (or `sofarpc_invoke_plan` for a no-network dry run).

## Local Source Schema

The MCP server parses local Java source only. It does not download Git repos, source jars, Maven dependencies, or load project classes.

The scanner discovers `src/main/java` at the workspace root and in nested modules, up to nine directory levels below `workspaceRoot`. If `workspaceRoot` itself points to a `src/main/java` directory, the scanner uses it directly.

Ignored:

- `src/test/java`
- `target`
- `build`
- `.git`
- `.idea`
- `node_modules`

Schema cache is stored under `~/.sofarpc/cache/schema/` and invalidated by source content fingerprint. Entries unused for 7 days may be cleaned.

## Runtime Boundaries

The pure-Go runtime covers direct BOLT generic invocation and the common Hessian2 value shapes used by DTO-style requests and responses. Declared Java argument and DTO field types are used for numeric encoding, so values such as `Integer`, `Long`, and `Double` do not depend on Go's JSON number shape. The current Java compatibility status is available through the read-only `sofarpc://compatibility` resource.

Known limits:

- object reference preservation is not implemented for request encoding; cyclic request values are rejected.
- `java.util.Date` request values must be epoch millis numbers; date/time strings are rejected during planning to avoid timezone ambiguity.
- Go request encoding for enum payloads without source schema and provider-specific Hessian extensions needs more compatibility work before relying on them broadly. Schema-known enum parameters and DTO fields are covered by Hessian oracle tests.
- Hessian2 map keys become strings during decoding, so both `result` and `rawResult` use string keys. Keys that stringify to the same value can collide.

### JSON services

A SOFARPC server decodes each request with the codec named in the request frame; the `serializeType` on `@SofaService` tells consumers which codec to use. sofarpc follows that declaration from the configured project's source, so callers never choose a format:

| Local declaration for the interface | Format sent |
|---|---|
| `bindingType = "bolt", serializeType = "json"`, and the method passes JSON admission | JSON (codec 12) |
| `serializeType = "hessian"` or `"hessian2"` | Hessian2 |
| no declaration, or a BOLT binding without `serializeType` | Hessian2 (unchanged behavior) |
| json declared but the method fails admission, or the declaration conflicts, uses a constant, a `uniqueId` or an unsupported format | Hessian2, with a warning naming the declaration and the reason |

Only `@SofaService` written directly on a concrete class is read; XML publishing, inherited annotations and `@Bean` factory methods are not. `sofarpc_describe` shows the matched declaration (`description.publish`), `sofarpc_invoke_plan` shows `serializeType`, `serializeTypeSource` and, for JSON, the exact `jsonBody`, and every invoke result carries `meta.serialization`.

JSON dispatches by method name and binds arguments to the declared generic types, so a method is sent as JSON only when it is the only method of that name on the interface and its parent interfaces, does not return `void`, and every argument type binds without guessing. `Object`, `Serializable`, raw collections, wildcards, type variables, abstract or interface DTOs, DTOs whose parent classes have no local source, and Jackson annotations that change binding all keep the method on Hessian2. Field names are sent as written; the target Jackson mapper also coerces mismatched scalars (for example a fraction into an integer), so check `jsonBody` first. Numbers bound to `BigDecimal` parameters and fields are sent as decimal strings (`1234567890.12345678` goes out as `"1234567890.12345678"`), because the target mapper reads a number with a fraction as a double and would round it.

JSON results are the plain business JSON tree: numbers keep full precision and keys such as `fields` or `items` are not rewritten. A remote error keeps only its message.

For both formats, transport failures before the first write attempt report `error.details.executionState = "notSent"`. Transport or decoding failures after a write attempt report `"unknown"` and `retrySafe = false`. SofaRPC MCP never resends automatically. Check server records before repeating the call, using `error.details.boltRequestId` or `meta.serialization.traceId` when available.

## Security Boundaries

`sofarpc mcp` is a local developer tool. Treat stdout as the JSON-RPC protocol stream; diagnostics and future logging must go to stderr. `sofarpc_probe` can dial an explicit address for diagnostics, so prefer configured servers when running against untrusted agent input.

The JSON-RPC protocol layer is the official `modelcontextprotocol/go-sdk` (stdio transport, lifecycle, framing, cancellation). On a handler panic the client receives only a fixed `internal error` message plus an `errorId`; the detail and stack go to stderr under that id.

## MCP Compliance

`sofarpc mcp` supports both MCP lifecycles over stdio. The stateless lifecycle is available starting with `v0.1.2-beta.3`.

**Stateless MCP (`2026-07-28`).** Start `sofarpc mcp` and send each JSON-RPC message as a newline-terminated line on stdin. Skip `initialize` and `notifications/initialized`. Each request must carry `io.modelcontextprotocol/protocolVersion` and `io.modelcontextprotocol/clientCapabilities` in `params._meta`. Use `{}` for client capabilities if you have none to declare. You can also include `io.modelcontextprotocol/clientInfo` to identify your client.

Call `server/discover` with the same metadata to query supported versions and server capabilities. If you already know the server supports `2026-07-28`, you can send `tools/list` as the first request. [MCP discovery specification](https://modelcontextprotocol.io/specification/2026-07-28/server/discover)

```json
{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}}}
```

**Legacy MCP (`2025-11-25` and earlier).** The server still accepts `2025-11-25`, `2025-06-18`, `2025-03-26`, and `2024-11-05` via the legacy handshake. Send `initialize` with the requested protocol version, wait for the response, then send `notifications/initialized` before calling tools. For an unsupported version requested through `initialize`, the server returns `2025-11-25` in the response.

If the first request is `tools/list` without the stateless metadata, the current Go SDK rejects it with JSON-RPC `error.code` set to `0` and the message `method "tools/list" is invalid during session initialization`.

Declared capabilities include `tools` (static list), `prompts`, and `resources`. Diagnostics go to stderr. The SDK propagates `notifications/cancelled` to the request handler's context. `sofarpc_invoke`, `sofarpc_doctor`, and `sofarpc_describe` emit `notifications/progress` when the client supplies `params._meta.progressToken`. Use a JSON string or integer for the token.

Every tool declares a per-tool `outputSchema` that describes the shape of its own `data` (not just the shared envelope). Small results are mirrored as the same JSON in a `text` content block; for results larger than 32 KiB, the full envelope remains in `structuredContent` and the text block becomes a pointer. `_meta.elapsedMs` is always present; `_meta.summary` and `requestId` are included when available.

Input and output schemas guide hosts and LLMs. Tool handlers report argument and business validation failures in an `app.Result` envelope (`isError` plus recovery information in `nextTool` / `recovery`). For example, an unknown field in `tools/call` arguments yields an invalid-arguments envelope. Invalid `tools/call` protocol parameters and unknown tool names yield JSON-RPC errors. `sofarpc_invoke` accepts only the advertised `paramTypes` / `orderedArguments` names — the former `types` / `args` aliases were removed.

The `prompts` capability advertises one user-selected workflow, `sofarpc.invoke_workflow` (the host surfaces it as a slash command or template; it is never auto-executed). Given an `intent` (and optional `server`/`project`/`service`/`method`/`serviceQuery`), it renders the recommended resolve → describe → invoke_plan → invoke path with the failure-recovery contract.

The `resources` capability exposes two read-only resources: `sofarpc://compatibility` — the Java/Hessian2 type support matrix as JSON — and `skill://using-sofarpc/SKILL.md`, the bundled agent skill. The config file itself is deliberately not exposed as a resource because it can carry credential-bearing attachments.

The server declares the MCP Skills extension (`io.modelcontextprotocol/skills`) and answers `skills/list` and `skills/get`. Resource visibility alone cannot confirm automatic loading. See [Checking the bundled Skill](#checking-the-bundled-skill) to avoid duplicate discovery.

The config-write tools (`sofarpc_config_save_*`) accept `dryRun: true` to validate and preview an entry without writing `config.json`. Attachment values are stored verbatim in the local config (treat them as credentials) and are always redacted in tool/resource output. Start the server with `--disable-config-write` to drop all four config-write tools.

Not supported (intentionally not advertised): `roots`, `sampling`, `elicitation`.

## Troubleshooting

- `CONFIG_INVALID`: fix `~/.sofarpc/config.json`; the tool will not overwrite broken JSON.
- `CONFIG_UNSUPPORTED_VERSION`: the config file was written by a newer unsupported version.
- `CONNECT_FAILED`: check the configured server address and network route.
- For `RPC_TIMEOUT`, inspect `error.details.executionState`. If it is `unknown` or an older version lacks this field and sending is uncertain, check business records first. Never resend automatically.
- unresolved external DTO fields: local source parsing cannot see external jar parents. Exact `paramTypes + orderedArguments` remains available.

## Test

CI and release jobs build and run the MCP self-test, vet, Go tests and BOLT oracle
on Linux, macOS and Windows for both amd64 and arm64. Windows ARM64 uses plain
tests under Go 1.25. The other five targets use `-race`. Run locally from the repo root:

```bash
go test ./...
```

Some tests need permission to bind `127.0.0.1`. With `jq` installed, `go test ./skills` runs the business outcome filter embedded in the Skill. This test skips when `jq` is unavailable.

Windows tests report skips when symlink privileges are missing or Wine reports
success without creating a link. CI requires working links. To reproduce the
strict checks and test offline archive verification and self-uninstall on Windows,
run these commands in PowerShell:

```powershell
$env:SOFARPC_REQUIRE_SYMLINKS = "1"
go test -count=1 -v ./internal/cli
pwsh -NoProfile -File ./scripts/test-install.ps1
```

On a Windows test host without Go, append `-PrebuiltBinary .\sofarpc.exe -ExpectedArch arm64` for a trusted cross-build. Use `amd64` on x64 hosts. The script serves local fixtures in place of downloads and checks the requested architecture, rejection of a bad checksum, installed binary hash, MCP self-test and uninstall cleanup.

### Release artifact checks

Linux CI requires `jq` so the embedded examples run. The Go suite also covers multi-profile previews and MCP Skill resources. CI and releases check archives and MCPB bundles for all six targets. Publishing waits for all six test jobs to pass.

To verify a fresh build, run these commands at the repository root on macOS or Linux. The verifier needs Python 3.9+ and Go. It executes the native binary, so use it only with trusted builds.

```bash
export VERSION=v0.0.0-test MCPB_VERSION=0.0.0-test
export DIST_ROOT="$(mktemp -d)"
DIST_DIR="$DIST_ROOT" bash scripts/package.sh
bash scripts/build-mcpb.sh
python3 scripts/verify-release.py
```

The verifier checks the upload set, SHA256SUMS, MCPB launch commands, identical binaries across package formats, platform, version and embedded Skill text. It also runs `skill check` and `mcp --selftest` on the native binary. Record JVM comparisons, actual host loading and deployment coverage separately for each release.

### Real-compatibility oracle (pre-release gate)

The hand-written Hessian2/BOLT codec is verified against real oracles — a JVM
running the alipay Hessian library, and the official `sofa-bolt-go` library. The
BOLT oracle lives in the `oracletest/` module (own `go.mod`, so the sofa-bolt-go
dependency tree stays out of the main module) and also runs in CI. Run the full
gate before cutting a release:

```bash
bash scripts/oracle-gate.sh
```

It runs both oracles and, crucially, treats a **skipped** oracle as a failure: the
Hessian oracle `t.Skip()`s when the JVM or the alipay Hessian jar (`~/.m2`) is
missing, and a skipped Go test still exits 0 — which would fake a pass. The gate
fails loudly instead, so green always means the codec was actually checked.

The Hessian oracle is excluded from CI (the alipay Hessian jar is an internal
artifact not on public Maven). The underlying commands, if you want to run one
directly:

```bash
go test ./internal/direct -tags hessian_oracle    # Go<->Java Hessian contract + golden bytes == real Java
go -C oracletest test -tags bolt_oracle ./...     # BOLT framing vs official sofa-bolt-go
```
