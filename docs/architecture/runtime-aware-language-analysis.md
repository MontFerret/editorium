# Runtime-aware Ferret language analysis

Full Vim Task 10 is blocked on a runtime-aware language API. The pinned
`ferretd` has versioned, in-memory source analysis over stdio LSP and
selected-runtime execution over its daemon API. The existing Vim bridge can
connect to the daemon and select a runtime, but the daemon has no operation
that combines that selection with analysis, completion, or function metadata.
The same split affects VS Code and JetBrains. [Daemon pin](../../ferretd.json)

## Analysis and execution in the editors

| Editor | Analysis backend | Execution environment |
| --- | --- | --- |
| VS Code | The language client starts `ferretd lsp` for file-backed Ferret documents. Diagnostics, completion, hover, and signature help come from that process. | The Run coordinator resolves the workspace runtime picker selection or an explicit launch override through the execution daemon. An empty selector follows the daemon default. [Language client](../../extensions/vscode/src/language-client.ts) · [Runtime coordinator](../../extensions/vscode/src/runtime/coordinator.ts) |
| JetBrains | The native LSP client starts `ferretd lsp` lazily for local Ferret files. The command uses the project directory. | The project execution connection uses the applied runtime configuration, and each Run configuration supplies its runtime selector. An empty selector follows the daemon default. [LSP descriptor](../../extensions/jetbrains/src/main/kotlin/org/ferretlang/jetbrains/lsp/FerretLspClientDescriptor.kt) · [Run configuration](../../extensions/jetbrains/src/main/kotlin/org/ferretlang/jetbrains/run/FerretRunConfiguration.kt) · [Execution connection](../../extensions/jetbrains/src/main/kotlin/org/ferretlang/jetbrains/daemon/FerretdDaemonConnection.kt) |
| Vim | Static file recognition, syntax highlighting, and buffer-local configuration work independently. | The existing bridge uses the `ferretd` Go client and the selected or default daemon runtime. Run keeps its saved-source policy. [Vim guide](../../extensions/vim/README.md) |

The pinned `lsp` command builds one full standard-library catalog and merges
it with its embedded API Reference. It accepts versioned full-text overlays
and uses Ferret compiler snapshots for diagnostics and language features.
Its inputs contain no Run selector, applied runtime configuration, or host
registration. Selecting or reloading a Wire runtime therefore has no effect
on the catalog LSP uses. The built-in execution runtime also starts with the
full standard library, which explains why the two environments can appear
aligned under the default setup. [LSP composition][lsp-command] ·
[Language service][language-dev] · [Native engine defaults][engine-defaults]

## Where runtime context is lost

- **Ferret Core** has the authoritative registration inside the engine,
  including host-provided functions and namespaces. `Engine.Functions()`
  exposes the finalized registry in-process. `Compiler.Analyze` parses an
  in-memory source and returns diagnostics and semantic facts. Its current
  entry point accepts neither an engine registry nor a cancellation context.
  The language service uses its catalog separately for candidate and symbol
  lookup. Registry names and arity can establish callable identity. Authored
  parameter names, types, returns, documentation, and deprecation require
  matching metadata. [Engine registry][engine-registry] ·
  [Compiler analysis][core-analysis] · [Function catalog][language-dev]
- **UAPI and Wire** carry source name and full text to compilation. UAPI exposes
  `Run`, `Compile`, and `CompileDebug`, with caller-owned plans and sessions.
  Wire carries compile failures with portable diagnostic details and returns
  an allocated plan on success. Its connection handshake can carry runtime
  identity and version. These interfaces expose neither the function catalog
  nor a language-analysis operation. A compile request is also insufficient
  to supply completion, symbol information, or diagnostics that the runtime
  would defer until execution. [UAPI runtime][uapi-runtime] ·
  [Wire plan][wire-plan] · [Wire connection and diagnostics][wire-runtime]
- **ferretd** resolves the exact name or configured default when acquiring a
  runtime binding. That binding reaches the native engine or the Wire host.
  `serve` uses the registered workspace's saved document to create an execution
  session. `ListRuntimes` returns the default name and configured target
  descriptors, with no claim about connectivity or function availability. The
  daemon API has no editor overlay or runtime-aware language service. Vim cannot
  use the existing connection to send an unsaved snapshot to its selected
  runtime for analysis. [Runtime owner][runtime-owner] ·
  [Session acquisition][session-acquisition] · [Daemon API][daemon-dev]

The LSP adapter can use the same authoritative backend once it exists. It
already translates protocol-neutral language requests and results. Its
current language service owns a fixed catalog and coalesces analysis by
document snapshot. Runtime-aware use also needs a resolved environment on
each request and invalidation for changes to either source or environment.
LSP request cancellation currently cancels a wait for analysis. Core analysis
runs independently once started. Current completion exposes insertion text
without an explicit replacement range. [Language service][language-dev] ·
[Analysis cache][analysis-cache] · [LSP completion conversion][lsp-conversion]

## Reproduced behavior

The local checks used Editorium `a171f1ae31d48c862d463df366916597b449bffe` on
macOS arm64 with `ferretd 1.0.0-alpha.15`, Ferret Core `v2.0.0-alpha.63`, UAPI
`v1.0.0-alpha.22`, and Wire `v1.0.0-alpha.6`. The execution check used system
Vim 9.1.1752. [Task 8 static baseline][task-8] · [Task 9 runtime baseline][task-9]

```sh
make test vim SUITE=conformance CASE=execution.wire
```

The fixture registers `DEMO::IDENTITY` and the shared case runs
`RETURN DEMO::IDENTITY(73)` through Vim on `App`. The case passed and recorded
`73`, Wire binding release, and cleanup of the host, bridge, editor harness,
and temporary environment. The run's `result.json` records the daemon
archive digest `622e5aa3c6593f491c179b15182242e17c31f035c96b1536e99ce2c09bc01c30`.
[Wire fixture](../../fixtures/wire-host/main.go) ·
[Source fixture](../../fixtures/conformance/execution/wire.fql) ·
[Conformance evidence guide](conformance-testing.md#running-the-shared-cases)

A separate protocol probe started the same binary with `lsp`, initialized a
temporary file-backed workspace, and opened the source at version 1. It sent
full-text `didChange` notifications with increasing versions and waited for
each matching `publishDiagnostics` before requesting features or applying
the next edit.

| Probe | Observed result |
| --- | --- |
| `RETURN DEMO::IDENTITY(73)` | Empty diagnostics. Hover on the callee showed only `Type: any`. Signature help inside the call returned `null`. |
| `RETURN DEMO::MISSING(73)` | Empty diagnostics. The publication alone could not distinguish the registered function from an unknown application function. |
| Completion at the end of `RETURN DEMO::IDE` | Zero candidates. |
| `RETURN math::ab` and `RETURN math::abs(-1)` | Completion included `math::abs`. Hover and signature help returned the documented signature. |
| `return ["🙂", )]`, then the original source | Syntax error on line 0 at UTF-16 columns 14–15, then an empty publication. The saved file bytes were unchanged and LSP exited cleanly. |

The probe exercised the daemon directly. The editor rows above describe the
production wiring verified in source. The scoped Vim pass is execution
evidence for the existing integration.

## Proposed upstream work

1. **Ferret and UAPI — runtime-backed language operations.** Reuse the compiler
   and the existing language projections in one backend that can see the
   selected engine's registrations. Define optional, read-only capabilities
   for diagnostics, contextual completion, catalog discovery, and qualified
   symbol and signature lookup. Return explicit completion edits and preserve
   structured diagnostic data and available authored metadata. Define when
   unknown host functions can be diagnosed before execution. Propagate
   cancellation where possible and bound compiler work when cancellation can
   only detach the waiter. Keep the existing required `Runtime` interface
   compatible for hosts that implement execution alone.
2. **Wire — transport the optional capabilities.** Use the existing logical
   connection to reach the selected host. Carry full source snapshots and
   position-aware queries without allocating plans, sessions, or executions.
   Carry an environment identity that distinguishes host replacement and
   catalog revisions even when the configured runtime name stays the same.
   Specify unsupported responses and verify the older-peer execution path
   during rollout. The current handshake validates an exact protocol revision,
   so an additive RPC still needs a tested version-negotiation rollout.
   [Wire handshake][wire-handshake]
3. **ferretd — share the backend across the daemon API and LSP.** Add an
   authenticated analysis capability to `serve` and expose it through the
   public client. Resolve the workspace and runtime with the existing daemon
   managers. Carry document identity, source revision, and full in-memory text
   per request. Keep snapshots private to the caller and return the resolved
   environment with each result. Specify one public coordinate system with
   half-open ranges, using the existing zero-based UTF-16 mapping as the
   basis. Validate ranges against the analyzed text since Wire's portable
   diagnostic spans use producer-defined units. Let LSP opt into this backend
   while retaining its standalone standard-library mode. Invalidate results
   on changes to workspace registration, runtime selection, daemon or host
   instance, or catalog revision. Test superseding edits, cancellation, empty
   and unsaved snapshots, Unicode and multiline edits, and simultaneous
   analysis and execution with independent cleanup. [Position mapping][language-dev] ·
   [Wire source units][wire-source]
4. **Editorium — adopt after the upstream interfaces are released.** Resume
   Vim Task 10 after the pinned daemon and compatible host provide the
   capabilities above. Keep analysis opt-in and reuse the existing Vim bridge.
   Explicitly attached daemons retain ownership of their process and workspace
   registrations. Treat the chosen runtime as the destination for any unsaved
   source sent to a hosted analyzer and make that destination visible before
   enabling analysis. Qualify native and Wire runtimes using shared scenarios,
   native stale-response and ownership regressions, and installed-plugin
   checks on the existing Vim matrix. Track VS Code and JetBrains adoption
   separately. Use a visible workspace analysis target following the applied
   daemon default unless a workspace-level target is selected. A per-launch
   override affects that launch only.

[lsp-command]: https://github.com/MontFerret/ferretd/blob/v1.0.0-alpha.15/cmd/ferretd/lsp.go
[language-dev]: https://github.com/MontFerret/ferretd/blob/v1.0.0-alpha.15/docs/development/language.md
[daemon-dev]: https://github.com/MontFerret/ferretd/blob/v1.0.0-alpha.15/docs/development/daemon.md#grpc-services-and-compatibility
[analysis-cache]: https://github.com/MontFerret/ferretd/blob/v1.0.0-alpha.15/internal/language/analysis_cache.go
[lsp-conversion]: https://github.com/MontFerret/ferretd/blob/v1.0.0-alpha.15/internal/lsp/language_conversion.go
[runtime-owner]: https://github.com/MontFerret/ferretd/blob/v1.0.0-alpha.15/internal/runtimes/owner.go
[session-acquisition]: https://github.com/MontFerret/ferretd/blob/v1.0.0-alpha.15/internal/exec/manager.go
[engine-defaults]: https://github.com/MontFerret/ferret/blob/v2.0.0-alpha.63/pkg/engine/engine_config.go
[engine-registry]: https://github.com/MontFerret/ferret/blob/v2.0.0-alpha.63/pkg/engine/engine_host_views.go
[core-analysis]: https://github.com/MontFerret/ferret/blob/v2.0.0-alpha.63/pkg/compiler/compiler.go
[uapi-runtime]: https://github.com/MontFerret/api/blob/v1.0.0-alpha.22/runtime.go
[wire-plan]: https://github.com/MontFerret/wire/blob/v1.0.0-alpha.6/proto/ferret/wire/v1/plan.proto
[wire-runtime]: https://github.com/MontFerret/wire/blob/v1.0.0-alpha.6/proto/ferret/wire/v1/runtime.proto
[wire-source]: https://github.com/MontFerret/wire/blob/v1.0.0-alpha.6/proto/ferret/wire/v1/source.proto
[wire-handshake]: https://github.com/MontFerret/wire/blob/v1.0.0-alpha.6/server/internal/grpcserver/runtime_service.go
[task-8]: https://github.com/MontFerret/editorium/pull/49
[task-9]: https://github.com/MontFerret/editorium/pull/51
