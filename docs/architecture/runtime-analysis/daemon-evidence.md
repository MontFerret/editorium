# Daemon and language protocol evidence

The `lsp` and `serve` subcommands of the same executable construct different services. The native client can select an application runtime for execution. The stdio language client can send the entire unsaved buffer. There is no shared selector or environment revision between those two requests. The observations below exercise the two paths independently and identify where their outputs can be compared. [LSP composition][lsp] · [Daemon composition][daemon] · [Session preparation][execution]

## Versions and replay

The macOS arm64 runs used system Vim 9.1.1752 and Go 1.27.4. The packaged daemon was built with Go 1.26.1. Editorium's native tests came from `3ebef74cf6185241467c0846a288809440b754fa`. The daemon release tag `v1.0.0-alpha.15` points to `6e839a3ae532a9c8fad2b0c9d626cfd8cd53d511`. The SHA-256 values are `622e5aa3c6593f491c179b15182242e17c31f035c96b1536e99ce2c09bc01c30` for the Darwin arm64 archive and `11f8e43e6f7b4cd210833157533bd0f015682ceb87894ba688df9659991be206` for its executable. Both the release and independently built upstream `main` at `1f4203dcd9b5e1b08c0e788231f7adcd1c69516d` use Ferret `v2.0.0-alpha.63`, UAPI `v1.0.0-alpha.22`, Wire `v1.0.0-alpha.6`, and the specs module `v1.12.0`. The two daemon trees differ only in Markdown. [Upstream changes][delta] · [Module manifest][modules]

From the Editorium root, run the following commands on macOS arm64. The Vim suite acquires the pinned daemon and builds the bridge. On another supported platform, use its acquired executable for `FERRETD`. The separate development build assumes a clean ferretd checkout at the revision above in `../ferretd`. The probe creates one temporary file and one stdio process, sets a deadline, checks each diagnostic publication's URI and version, and joins the process. [Probe][probe] · [Native Vim test entry point][vim-tests]

```sh
make test vim
FERRETD="$PWD/.dist/ferretd/1.0.0-alpha.15/darwin-arm64/extracted/ferretd" \
  go test -count=1 -v fixtures/investigations/runtime-analysis/lsp/probe_test.go

(
  set -e
  scratch=$(mktemp -d)
  trap 'rm -rf "$scratch"' EXIT
  go -C ../ferretd build -mod=readonly -o "$scratch/ferretd-dev" ./cmd/ferretd
  FERRETD="$scratch/ferretd-dev" \
    go test -count=1 -v fixtures/investigations/runtime-analysis/lsp/probe_test.go
)
```

## What the two binaries returned

Both processes advertised full text synchronization (`change=1`), open/close notifications, completion, hover, signature help, and workspace folders at initialization. The fixture opened a file containing `RETURN 42\n` on disk and sent the following nine in-memory versions. The controls test whether valid, incomplete, and malformed text produce distinguishable responses. The custom cases ask whether the service can distinguish the registered one-argument host function from an absent function or a wrong arity. The direct LSP client is the tested surface. VS Code and JetBrains route to this subcommand. Vim currently has no language client. [Frames and assertions][probe] · [LSP adapter][adapter] · [Custom registration][fixture]

| Version | Full text | Published diagnostics | Position-sensitive result |
| --- | --- | --- | --- |
| 1 | `RETURN math::abs(-1)` | Empty | Hover and signature help showed `math::abs(number: Int \| Float)` and the absolute-value documentation. Hover also reported the expression type as `any`. |
| 2 | `RETURN math::ab` | `SyntaxError` at column 15 | Completion at end returned 39 namespace candidates including `math::abs`. |
| 3 | `RETURN DEMO::IDENTITY(73)` | Empty | Hover supplied only `Type: any`. Signature help returned JSON `null`. |
| 4 | `RETURN DEMO::IDE` | `SyntaxError` at column 16 | Completion at end returned `[]`. |
| 5 | `RETURN DEMO::MISSING(73)` | Empty | Same type-only hover and `null` signature as the registered function. |
| 6 | `RETURN DEMO::IDENTITY(1, 2)` | Empty | Same type-only hover and `null` signature at the wrong arity. |
| 7 | `return ["🙂", )]` | `SyntaxError` at zero-based UTF-16 range [14,15) on line 0 | Message identified an unexpected closing delimiter. |
| 8 | `RETURN "é" + missing` | `NameError` at UTF-16 [13,20) on line 0 | Message identified the undefined variable `missing`. |
| 9 | `RETURN 42` | Empty | Prior error cleared. The saved bytes still included their original newline. |

Both probes passed and both daemons exited successfully after `shutdown` and `exit`. Each request used the preceding publication as a barrier. This exercises versioned changes and incomplete source. Reversing publication order requires the separate deterministic test below. An empty function-call diagnostic cannot establish resolution. The target-aware execution control uses the real application host. [Language diagnostics][diagnostics] · [Execution fixture][fixture]

For version 8 the upstream UAPI compilation test submits the same text, receives exactly one portable diagnostic and checks the primary annotation at one-based line 1, byte column 15 and half-open byte span [14,21). Decoding the bytes of that same source yields the LSP range [13,20). The pinned native adapter also uses that content to map portable spans for daemon clients. Wire leaves span offsets producer-defined, while its Position field specifies zero-based columns. The Core producer and Wire disagree about the column base in the [ASCII EOF reproduction](core-and-wire.md#diagnostic-coordinate-compatibility). Mapping the native span succeeds here, but cannot establish the offset units of another host. Runtime Wire also has no completion or hover operation to compare directly with LSP. [Portable coordinate test][coordinates] · [Daemon conversion][convert] · [Runtime Wire ranges][ranges]

## Runtime routing, stale work, and resource ownership

There is a residual publication window in the released LSP adapter. It checks `IsCurrent`, releases the service lock, builds the protocol message, then sends it. An intervening close/reopen can reuse the client version. Cache tests demonstrate rejection of stale internal generations; they do not force a native editor overwrite during this final send. Treat this as a source-inspected risk and add a publication/application barrier to the future cross-client tests. [Publisher](https://github.com/MontFerret/ferretd/blob/v1.0.0-alpha.15/internal/lsp/lifecycle.go#L96)

The following existing tests ran at both exact daemon revisions. Use `-mod=readonly` so an ignored, locally generated vendor tree cannot substitute different dependency versions. The commands below select 15 top-level tests across three packages. All passed. The integration harness constructs the real daemon and Wire host and connects public clients on loopback. The language-cache tests use barriers inside the service to control compiler completion order. The LSP RPC tests use a controlled handler and JSON-RPC connection. [Daemon fixture][daemon-fixture] · [RPC tests][rpc-tests] · [Analysis tests][cache-tests]

```sh
go -C ../ferretd test -mod=readonly -count=1 -v ./internal/language \
  -run '^Test(AnalysisCache(CoalescesConcurrentRequests|CancellationDoesNotCancelAtomicOwner|LateOldResultCannotReplaceNewSnapshot)|OverlayGenerationRejectsStaleReportsWhenClientVersionIsReused|WorkspaceGenerationRejectsCacheAfterDeleteAndRecreate)$'
go -C ../ferretd test -mod=readonly -count=1 -v ./internal/lsp \
  -run '^TestRPCHandler(CancellationReturnsLSPCancellationCode|RequestsWaitForEarlierLifecycleNotification)$'
go -C ../ferretd test -mod=readonly -count=1 -v ./internal/integration \
  -run '^Test(SessionRuntimeThroughSupportedClient|WorkspaceCloseCancelsWireAcquisition|NewSessionAcquiresAfterWireDisconnect|WireSessionCloseReleasesPlansBeforeBinding|WireConnectionLossAndExplicitReplacement|CompilationProducesPortableByteCoordinates|DAPWireRuntimeDebuggingAndHostOwnership|BoundWireSessionDebugSourceAndFilesystemOptions)$'
```

| Scenario | Expected discriminator and actual outcome |
| --- | --- |
| Runtime isolation and selection (C, D) | One saved program calls `TASK3_APPLICATION_VALUE() + @offset`. On the application runtime the plan returned `42` twice serially and four times concurrently on one binding. On native, the same file compiled and the execution failed. A second application session still worked after cancellation of the first acquisition. Each session acknowledges a resolved runtime name. There is no corresponding language-service request for either selection. [Selected sessions][sessions] |
| Source races and cancellation (F) | A delayed old report could not replace the current service cache. Reopening a URI with the same client version invalidated the previous report. Concurrent identical requests made one compiler call. Cancelling the waiter returned while the compiler remained active and completed once released. The RPC adapter returned its cancellation code and ordered a request after a prior lifecycle notification. Those tests establish source-generation handling inside the service. They do not exercise a delayed runtime catalog or prove that an editor drops every stale feature reply. [Cache implementation][cache] · [Cache tests][cache-tests] · [RPC tests][rpc-tests] |
| Disappearance and recovery (G) | Removing a workspace file and refreshing prevented reuse of its old analysis. Recreating it at the same path produced a higher generation and a fresh report. On the execution path, workspace close cancelled a held Wire acquisition, and after an actual Wire disconnect a new session acquired the configured replacement. LSP has no access to that runtime connection, so runtime disappearance during targeted language analysis cannot be exercised on these versions. [Source generation tests][cache-tests] · [Acquisition and reconnection][sessions] · [Host replacement][wire-tests] |
| Debug alongside execution | The debug preparation test observed one Wire acquisition, one ordinary compile and one debug compile on the bound runtime, retaining the source captured at session creation. The DAP suite exercised complete, terminate and disconnect paths, and the host survived. The plan-before-binding cleanup test covered successful cleanup and a plan close error. Shared-runtime analysis/debug contention cannot be measured through the exposed language interfaces. [Debug preparation][sessions] · [DAP ownership][dap-tests] |

**Shared daemon (H).** The native Vim test starts one authenticated, independently managed `serve` process. One Go client registers a root. A second creates and runs its own 60-second program. A real Vim instance attaches and runs against the same registration. After Vim exits, the owner still sees its root and the second client still sees its running execution. The registered symlink has its own ID. Closing that registration makes Vim reject the alias even while the physical-root registration exists. Closing the physical registration leaves the daemon with zero workspaces after Vim's next attempt. The owner shuts down the process and the test waits for it. This verifies graceful client isolation for execution. Multi-client analysis on this daemon is unsupported. [Native ownership test][external] · [Vim assertions][external-vim] · [Workspace RPC][workspace-rpc]

```sh
EDITORIUM_VIM_RUNTIME="$PWD/extensions/vim" \
EDITORIUM_VIM_BUILT="$PWD/.dist/vim/dev/ferret-vim-bridge" \
EDITORIUM_VIM_DAEMON="$PWD/.dist/ferretd/1.0.0-alpha.15/darwin-arm64/extracted/ferretd" \
  go -C extensions/vim/bridge test -mod=readonly -count=1 -v -run '^TestExternalDaemonOwnershipInVim$' .
```

The named external test and its registered-symlink subtest both passed. `make test vim` also passed the bridge suite and all 16 native cases. The initial sandboxed launch failed before daemon readiness and the owned-process test timed out. The successful runs used permission to bind loopback. This establishes ordinary client cleanup on this host. Abrupt transport loss and a foreign client deliberately closing a shared registration have different ownership implications.

## State boundaries in source

- **Language process.** `lsp` creates its own workspace manager, compiler and one immutable function catalog. The catalog registers the full standard library in a fresh library and joins normalized callable names and arities to the daemon's embedded reference. Runtime-only entries can yield generated parameter placeholders. Reference-only entries are omitted with warnings. The service overlays full text by URI and generation. For unopened files it falls back to retained workspace state. The cache keys a URI by overlay generation or workspace ID and document generation. Nothing in that key identifies a host. Diagnostics derive from the compiler snapshot. Completion combines visible symbols, syntax context and catalog entries. Hover and signature help consult that catalog for registered names. [Catalog construction][default-catalog] · [Catalog lookup][catalog] · [Snapshot resolution][cache] · [Completion][completion]
- **Execution daemon.** `serve` makes an instance UUID, a workspace manager, a runtime owner, an execution manager, and a gRPC server. The startup target catalog stores configured providers and their endpoints. Function registrations belong to the runtime. Acquiring the configured default or an exact name borrows the shared native root or establishes an independent Wire binding. `CreateSession` refreshes the saved workspace-relative file, captures URI, revision and text, then compiles on the selected binding. A successful session owns its normal plan and can later compile the same captured source for debug. Failed construction releases partial resources. [Composition][daemon] · [Session preparation][execution] · [Binding release][binding]
- **Multi-client boundary.** Workspace IDs and execution sessions live in daemon managers. Workspace Close accepts an ID and invokes the manager directly. The server has no per-connection workspace lease. A client closing its transport and a client issuing Close are distinct operations. Explicit cleanup and workspace teardown govern session resources. The native integration's orderly detach verifies that a cooperative participant can preserve another's resources. Different LSP processes have independent overlays even if both open the same filesystem root. The exposed CLI provides separate LSP and daemon entry points. The internal language service accepts a workspace manager and catalog at construction, so separate processes are a property of the current composition. [Workspace RPC][workspace-rpc] · [Language constructor][service] · [Snapshot cache][cache]

[probe]: ../../../fixtures/investigations/runtime-analysis/lsp/probe_test.go
[fixture]: ../../../fixtures/wire-host/main.go
[vim-tests]: ../../../tools/editorium/vim.go
[external]: ../../../extensions/vim/bridge/external_test.go
[external-vim]: ../../../extensions/vim/test/external.vim
[delta]: https://github.com/MontFerret/ferretd/compare/6e839a3ae532a9c8fad2b0c9d626cfd8cd53d511...1f4203dcd9b5e1b08c0e788231f7adcd1c69516d
[modules]: https://github.com/MontFerret/ferretd/blob/1f4203dcd9b5e1b08c0e788231f7adcd1c69516d/go.mod
[lsp]: https://github.com/MontFerret/ferretd/blob/6e839a3ae532a9c8fad2b0c9d626cfd8cd53d511/cmd/ferretd/lsp.go
[daemon]: https://github.com/MontFerret/ferretd/blob/6e839a3ae532a9c8fad2b0c9d626cfd8cd53d511/internal/daemon/composition.go
[execution]: https://github.com/MontFerret/ferretd/blob/6e839a3ae532a9c8fad2b0c9d626cfd8cd53d511/internal/exec/manager.go
[adapter]: https://github.com/MontFerret/ferretd/blob/6e839a3ae532a9c8fad2b0c9d626cfd8cd53d511/internal/lsp/server.go
[service]: https://github.com/MontFerret/ferretd/blob/6e839a3ae532a9c8fad2b0c9d626cfd8cd53d511/internal/language/service.go
[diagnostics]: https://github.com/MontFerret/ferretd/blob/6e839a3ae532a9c8fad2b0c9d626cfd8cd53d511/internal/language/diagnostics.go
[default-catalog]: https://github.com/MontFerret/ferretd/blob/6e839a3ae532a9c8fad2b0c9d626cfd8cd53d511/internal/language/default_catalog.go
[catalog]: https://github.com/MontFerret/ferretd/blob/6e839a3ae532a9c8fad2b0c9d626cfd8cd53d511/internal/language/function_catalog.go
[completion]: https://github.com/MontFerret/ferretd/blob/6e839a3ae532a9c8fad2b0c9d626cfd8cd53d511/internal/language/completion.go
[cache]: https://github.com/MontFerret/ferretd/blob/6e839a3ae532a9c8fad2b0c9d626cfd8cd53d511/internal/language/analysis_cache.go
[cache-tests]: https://github.com/MontFerret/ferretd/blob/6e839a3ae532a9c8fad2b0c9d626cfd8cd53d511/internal/language/analysis_cache_test.go
[rpc-tests]: https://github.com/MontFerret/ferretd/blob/6e839a3ae532a9c8fad2b0c9d626cfd8cd53d511/internal/lsp/rpc_handler_test.go
[daemon-fixture]: https://github.com/MontFerret/ferretd/blob/6e839a3ae532a9c8fad2b0c9d626cfd8cd53d511/internal/integration/daemon_fixture_test.go
[sessions]: https://github.com/MontFerret/ferretd/blob/6e839a3ae532a9c8fad2b0c9d626cfd8cd53d511/internal/integration/session_runtime_test.go
[dap-tests]: https://github.com/MontFerret/ferretd/blob/6e839a3ae532a9c8fad2b0c9d626cfd8cd53d511/internal/integration/dap_runtime_test.go
[wire-tests]: https://github.com/MontFerret/ferretd/blob/6e839a3ae532a9c8fad2b0c9d626cfd8cd53d511/internal/integration/wire_runtime_test.go
[coordinates]: https://github.com/MontFerret/ferretd/blob/6e839a3ae532a9c8fad2b0c9d626cfd8cd53d511/internal/integration/runtime_contract_test.go
[convert]: https://github.com/MontFerret/ferretd/blob/6e839a3ae532a9c8fad2b0c9d626cfd8cd53d511/internal/diagnostic/error_extraction.go
[binding]: https://github.com/MontFerret/ferretd/blob/6e839a3ae532a9c8fad2b0c9d626cfd8cd53d511/internal/runtimes/binding.go
[workspace-rpc]: https://github.com/MontFerret/ferretd/blob/6e839a3ae532a9c8fad2b0c9d626cfd8cd53d511/internal/grpc/workspace_service.go
[ranges]: https://github.com/MontFerret/wire/blob/v1.0.0-alpha.6/proto/ferret/wire/v1/source.proto
