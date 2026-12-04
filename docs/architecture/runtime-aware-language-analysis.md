# Runtime-aware Ferret language intelligence

## Executive summary

Editorium can run a saved FQL program on a selected runtime. It cannot currently ask whether the same runtime supplies a callable in the active buffer. With the pinned tools, `DEMO::IDENTITY(73)` produced `73` on the application host. Standalone LSP gave its call, a nonexistent call, and a wrong-arity call the same empty diagnostics. All three compiled on the host. Collecting the execution output exposed the differences. The standard-library control, `math::abs`, had a documented signature. A clean diagnostics list, a successful compile, and a selected runtime name each answer a different question. [Core and Wire replay](runtime-analysis/core-and-wire.md) · [Daemon replay](runtime-analysis/daemon-evidence.md) · [Editor observations](runtime-analysis/editors.md)

**Recommendation.** Have the runtime describe the effective environment that will bind the call. Give ferretd's existing language service that description and the caller's source snapshot. Let LSP and the daemon client project the same results. A pinned ferretd test already supplies a custom registry to this service and obtains contextual completion, hover and three fallback signatures without invoking a host function. That is evidence for the metadata route. It does not establish that an arbitrary remote implementation can be modeled by a list of names and arities. Start with the existing upstream descriptor and discovery initiatives. Require a counterexample before adding host-side analysis RPCs. [Configured-registry test][configured] · [Upstream registration initiative][initiative]

**Beta decision.** Resolve compatibility-affecting questions about registration, descriptor completeness, and capability evolution before freezing those contracts. The three editor migrations, a remote analyzer, and receiver invocation need no new release gate from this investigation. The conclusions below are recommendations for the contract owners.

| Editor | Observed effect |
| --- | --- |
| VS Code and JetBrains | In each native editor, the same open document returned `73` on `App` and failed with `UnresolvedSymbol` after switching to `local`. Its LSP process stayed alive. Both selections produced empty live diagnostics and a type-only hover for the call. Neither editor offered the custom qualified completion. Both reported the exact UTF-16 span of an unsaved syntax error. |
| Vim | The real bridge ran the saved custom call on `App` and released the Wire binding. Vim ships static syntax support and runtime-name selection. Its command-line completion and Run errors do not provide buffer analysis. |

The [editor capability matrix](runtime-analysis/editors.md) identifies the native action or source evidence for each capability, including which signature-help observations reached the editor UI.

## Revisions and method

Default branches were resolved from GitHub on December 4, 2026. The Editorium candidate at the start was `3ebef74cf6185241467c0846a288809440b754fa`. Its editor implementations and test hosts match `main`. Versions below describe the build or source actually examined. The public UAPI module is `github.com/MontFerret/api`. Core's `uapi` package adapts its engine to that interface.

| Repository | Released input consumed by Editorium | Development revision and comparison |
| --- | --- | --- |
| Editorium | VS Code manifest 0.3.0, JetBrains 0.2.0, experimental Vim 0.1.0 at the candidate | [a171f1ae31d48c862d463df366916597b449bffe](https://github.com/MontFerret/editorium/commit/a171f1ae31d48c862d463df366916597b449bffe). The starting PR changed two documents. Native runs use development test hosts. |
| ferretd | `v1.0.0-alpha.15` at `6e839a3ae532a9c8fad2b0c9d626cfd8cd53d511` | [1f4203dcd9b5e1b08c0e788231f7adcd1c69516d](https://github.com/MontFerret/ferretd/compare/v1.0.0-alpha.15...1f4203dcd9b5e1b08c0e788231f7adcd1c69516d). Four commits, documentation and contributor guidance only. |
| Ferret Core | `v2.0.0-alpha.63` at `6d70e9c3e4fdd9bbc642c137b2fe84ec04b5082f` | [dead18b06ddfe8da6e3587850882f975d01af9d4](https://github.com/MontFerret/ferret/compare/v2.0.0-alpha.63...dead18b06ddfe8da6e3587850882f975d01af9d4). Compiler lowering and VM internals changed. The Core appendix identifies the development probe separately. |
| UAPI | `v1.0.0-alpha.22` at `b92c0fb17a82eee79763b65ca934a41c69855f19` | [b6dda19a4609eec6038f081c724112701cd15d7f](https://github.com/MontFerret/api/compare/v1.0.0-alpha.22...b6dda19a4609eec6038f081c724112701cd15d7f). Two documentation/guidance commits. |
| Wire | `v1.0.0-alpha.6` at `6acea8c3b8fe11eb20b0ae514205f61f8b15dc0a` | [51a382ef644cac4991f8210d70cb9865383132de](https://github.com/MontFerret/wire/compare/v1.0.0-alpha.6...51a382ef644cac4991f8210d70cb9865383132de). Two documentation/guidance commits. |
| Lab | Independently distributed CLI. No Editorium runtime dependency. | [8d3706c8dea1acba0530a341b5d7c808abc93a83](https://github.com/MontFerret/lab/blob/8d3706c8dea1acba0530a341b5d7c808abc93a83/go.mod) pins Core `v2.0.0-alpha.62`, UAPI `v1.0.0-alpha.21`, Wire `v1.0.0-alpha.4`. Its backends are audited on their own terms. |
| Specs | `v1.12.0` at `e40d49e0514def62823fcba1d884eee506066154` | Supplies the API Reference representation consumed by ferretd. Consulted for metadata ownership. [Registration/schema work](https://github.com/MontFerret/specs/issues/1) |

The pinned macOS arm64 release executable identifies a clean alpha.15 build with Go 1.26.1 and all four pinned dependencies above in `go version -m`. Its SHA-256 is `11f8e43e6f7b4cd210833157533bd0f015682ceb87894ba688df9659991be206`. Release archives, locally built executables, Go component tests, editor hosts, and source inspections are distinguished in the evidence. The appendices give fixtures, commands, expected results, actual outputs, and limitations. [Daemon pin](../../ferretd.json) · [Wire fixture lock](../../fixtures/wire-host/go.mod) · [Shared test methodology](conformance-testing.md#running-the-shared-cases)

## Current architecture and request flow

`ferretd serve` offers the editor-facing daemon gRPC API. **Wire** connects that daemon or another runtime client to a host implementing UAPI. **LSP** connects editors to a separate language service over stdio. The daemon's local transport, the host endpoint, and the file-backed LSP document have separate identities. Calling the first two connections “Wire” obscures which one accepts source text.

```mermaid
flowchart LR
    IDE["VS Code / JetBrains"] -->|URI, version, full text| LSP["ferretd lsp"]
    LSP --> LS["language.Service + private workspace + overlays"]
    LS --> Core["Core Analyze"]
    LS --> Cat["full stdlib registry + embedded reference"]
    IDE -->|workspace, file, selector| S["ferretd serve"]
    Vim["Vim bridge"] --> S
    IDE -->|DAP launch| D["per-launch ferretd dap"]
    S --> M["workspace + execution + runtime managers"]
    D --> Own["separate managers in adapter"]
    M --> Native["embedded UAPI engine"]
    Own --> NativeD["adapter's embedded engine"]
    M -->|Wire| Host["configured application runtime"]
    Own -->|Wire| Host
    Lab["Lab CLI"] -->|chosen backend| Backend["builtin / Wire / other adapter"]
```

| Initiator and operation | Protocol, implementation, source and lifetime |
| --- | --- |
| Editor or bridge discovers/selects a runtime | `ListRuntimes` reads the daemon's immutable startup configuration. It returns a default name and sorted descriptors without connecting. The editor stores its selection or launch override. Each acquisition resolves an exact name or the current daemon default. A Wire acquisition owns its connection, a native acquisition borrows the root. [Daemon catalog][catalog] · [Runtime bindings][bindings] |
| Editor registers a workspace | `serve` opens the absolute, cleaned root in its process-local manager and returns a workspace ID. Other clients can refer to that registration. Explicit close affects its child sessions. LSP initializes roots in its own manager and opens a caller overlay keyed by file URI. A shared spelling of the path creates no cross-process registration. [Workspace manager][workspace] · [LSP composition][lsp] |
| Editor edits, analyzes, produces and publishes diagnostics | LSP full-text open/change advances an overlay generation. The language service prefers that overlay over its retained workspace source and calls `Compiler.Analyze` on an immutable snapshot. It projects Core diagnostics, maps spans, checks the current snapshot, and asynchronously publishes the diagnostics with the client version where available. Closing the document clears diagnostics. A cancelled waiter can return while the Core operation completes. [Analysis cache][cache] · [Publication][publish] |
| Editor requests contextual completion | A position on the current source selects visible symbols, namespace aliases, parameters, keywords and relevant entries from the language service's fixed function index. The adapter returns insertion text. The index is built on LSP startup and has no selected-host input. [Completion implementation][completion] |
| Language service discovers functions and retrieves signatures, documentation and hover | It registers the full standard library in a fresh library, indexes names and callable arities, and joins the embedded reference by normalized name. Reference-only names are omitted. Runtime-only names get fallback signatures. In-process callers can inject a different catalog. Editor requests get contextual results through LSP. There is no corresponding selected-host catalog lookup in released UAPI or Wire. [Catalog construction][defaultcat] · [Reference merge][merge] · [Core and Wire audit](runtime-analysis/core-and-wire.md) |
| Direct runtime client compiles | UAPI and host Wire accept a source name and full in-memory text. Compile creates a caller-owned plan or returns a structured error. CompileDebug creates a debug plan. Neither requires an editor save. Plan acceptance can precede host-call resolution. [Wire plan][plan] · [Compile and execute replay](runtime-analysis/core-and-wire.md) |
| Editor launches Run | The daemon refreshes the registered relative file, retains its text, URI and revision, resolves the runtime, acquires a binding and compiles. The execution session owns the plan and binding. The client starts/watches execution, consumes output and closes its resources. Workspace closure also settles descendants. Editor save policy determines what reaches disk. [Session acquisition][exec] · [Editor matrix](runtime-analysis/editors.md) |
| Editor prepares Debug | VS Code and JetBrains prepare the selected target and launch their DAP adapter. The adapter owns a separate runtime catalog, workspace and execution/debug managers, opens the saved path, and uses the retained binding and source for debug compilation. DAP's acknowledgment of a target name establishes launch routing. Vim has no debug launch. [DAP launch][dap] · [Adapter composition][composition] |
| Lab runs a source | CLI backend selection determines whether Lab uses the embedded runtime, a Wire client, or a different execution adapter. Its input and runtime lifecycle belong to that command. How an adapter treats compilation and outputs is covered in the [Lab audit and replay](runtime-analysis/core-and-wire.md). |

```mermaid
sequenceDiagram
    participant E as Editor
    participant L as LSP language service
    participant S as Execution daemon
    participant H as Application host
    E->>L: didOpen(version, application function call)
    L-->>E: Empty diagnostics from source analysis
    E->>S: Select App for saved-file Run
    S->>H: Compile, create session, run
    H-->>S: Execution output
    E->>L: SignatureHelp on same call
    L-->>E: Fixed LSP catalog has no entry
    Note over L,S: No shared selection, source revision or environment token
```

## Semantic authority, synchronization and isolation

The effective environment includes language/compiler compatibility, analysis-relevant options, registered namespaces and callable arities, source-scoped aliases and declarations, and any host descriptors actually available for modules, types or capabilities. Runtime parameter **names** may be helpful for completion. Their values, open files, handles, credentials, output streams, debug state, and arbitrary Go callbacks have no place in an editor's catalog. Working directory or FS capability can affect execution without proving anything about a particular function's existence. Treat a module resolver as an analysis input only when the runtime actually supplies that semantics. Core's partial source analysis and the host's effective dispatch table are complementary authorities. In the replay one native plan returned 31 and 47 for the same call in two sessions, although the engine-level registry lacked the name in both. [Core inputs and exposures](runtime-analysis/core-and-wire.md)

Core's finalized engine registration is inspectable in-process. Its shape hash covers names and arities. An embedding can add VM functions through native session options, and two hosts with the same shape can have different implementations or documentation. A given engine registry therefore needs a scope and a completeness claim. An arbitrary embedding callback is not safe to run merely to learn what it registers. An embedding that cannot describe a session's environment must report that limitation. The portable session contract and raw native embedding surface have different options. [Engine view][engine] · [Native session escape hatch][sessionopts] · [Core and Wire replay](runtime-analysis/core-and-wire.md)

| State | Owner and identity today | Required invalidation in the proposed service |
| --- | --- | --- |
| Unsaved source | Client and LSP overlay. URI + monotonic client version within an open lifetime. Internal generation distinguishes close/reopen even when the version repeats. | An edit, close/reopen or disconnect supersedes the client's result. The editor checks again immediately before applying a response or completion edit. |
| Saved source and workspace | Daemon instance + registered workspace ID + document revision/generation. The same path can be removed, reopened or present in overlapping roots. | Removing/replacing a registration or changing resolution settings invalidates dependent contexts. The owner alone closes a shared registration. |
| Selection and runtime | Editor selection/launch override, startup catalog default, exact acquisition, optional Wire host identity and a connection ID. Neither the configured name nor the version is a catalog revision. | Selection change, daemon replacement, same-name host replacement, capability change or broken binding invalidates affected requests. Discovery rechecks the actual binding. |
| Function/type metadata | Immutable per-service LSP index, separately built engine registry, optional reference version. No selected-host catalog version, completeness claim, or change notification crosses Wire. | Runtime supplies a coherent snapshot/revision and its scope, including relevant options and language version. If a host cannot signal changes, bound reuse to a guaranteed lifetime or revalidate before reuse. |
| Requests and resources | LSP request ID cancels that wait. Daemon acquisition ID is workspace scoped. Executions live under sessions. Wire plans and children live under their logical connection. A daemon client's socket closing does not close shared registrations. | Own overlays, outstanding work, results and their teardown per analysis client. Reclaim on disconnect; share only immutable metadata within its authorized scope. Leave Run/Debug resources under their existing owners. |

[Overlay and cache][cache] · [Daemon protocol and lifecycle][daemon] · [Shared-client evidence](runtime-analysis/daemon-evidence.md)

## Behavioral evidence

| Scenario | Reproduction and interpretation |
| --- | --- |
| A. Standard baseline | Exercise documented `math::abs` across completion, signature, hover, diagnostics and execution. This identifies a working language path and an executable control. [Daemon](runtime-analysis/daemon-evidence.md) · [Core](runtime-analysis/core-and-wire.md) |
| B. Custom function | Compare `DEMO::IDENTITY(73)`, `DEMO::MISSING(73)` and a two-argument identity call. Check the execution output or error, not just allocation of the plan or output handle. The fixture provides arity and a handler, with no authored prose. [Runtime](runtime-analysis/core-and-wire.md) · [Editor](runtime-analysis/editors.md) |
| C–D. Isolation and switching | Vary only the runtime while holding document identity and source fixed. Distinguish a host-specific success from an editor displaying another environment's metadata. [Cross-editor matrix and replay](runtime-analysis/editors.md) |
| E. Unsaved source | Use versioned invalid and corrected overlays, a non-BMP character and unchanged disk bytes. Verify saved-source Run independently. [Daemon trace](runtime-analysis/daemon-evidence.md) · [Native hosts](runtime-analysis/editors.md) |
| F. Superseded results | Use deterministic overlay and workspace-generation tests and cancel a waiter. The release has source staleness defenses. A delayed target-specific catalog reply cannot be injected through an absent API. [Staleness evidence](runtime-analysis/daemon-evidence.md) |
| G–H. Loss and shared daemon | Hold an acquisition across removal or host loss. Connect independent clients to the same workspace and distinguish closing a client from explicitly closing its shared parent. [Lifecycle and ownership replays](runtime-analysis/daemon-evidence.md) |
| I. Wire and LSP | Submit equivalent program text through the interfaces that accept it. Preserve diagnostic category, source and producer units. Capability gaps are explicit. LSP's fixed catalog means an equal runtime context cannot be supplied to both released endpoints. [Wire](runtime-analysis/core-and-wire.md) · [LSP](runtime-analysis/daemon-evidence.md) |

Three existing catalog tests and three DAP target-preparation tests also passed locally on alpha.15. The first exercises mixed-case custom overloads and parameter-name completion through the *internal* service. The reference test intentionally retains both authored overloads when only one runtime arity is registered. Matching a name in a separately produced reference is insufficient evidence that both overloads execute on this host. DAP acknowledges `local`, rejects malformed selectors, and recovers from an offline default when explicitly given a reachable target. Replay from the pinned ferretd checkout:

```sh
GOWORK=off go test -mod=readonly -count=1 -v \
  -run '^(TestConfiguredRegistryAndParametersDriveLanguageFeatures|TestFunctionCatalogMergesAuthoritativeReferenceAndPreservesFallback|TestStandardLibraryMetadataEnrichesLanguageFeatures|TestDAPRawRuntimeCapabilitiesAndAcknowledgment|TestDAPSelectionValidationBeforePreparation|TestDAPUnavailableWireDefaultIsLazy)$' \
  ./internal/language ./internal/dap
```

## Architectural alternatives

| Alternative | What it can deliver | Cost, compatibility and disposition |
| --- | --- | --- |
| A. Runtime-aware LSP | Preserves native editor document synchronization, positions and presentation. LSP still needs an authoritative binding, compatible compiler and catalog with invalidation. | Good editor adapter. Making LSP the sole access path requires bridges and non-editor clients to own a document protocol and repeats the routing problem for shared daemons. |
| B. Full analysis on the host over Wire | Can respect a private/custom compiler or host-only resolution, if implemented by that host. Works without exporting an exhaustive catalog. | Larger optional public surface, frequent text transfers, remote cancellation and per-client authorization. The examples establish a need for runtime context, not universal host execution of analysis. Reserve for demonstrated semantic differences or a host that cannot export metadata. |
| **C. Shared ferretd service with protocol adapters** | Reuses Core analysis and existing catalog projections. One authorized binding supplies the selected descriptor snapshot. LSP and the daemon-facing bridge use the same resolver and invalidation rules. | Recommended. Existing adapters and execution-only peers can be migrated incrementally. Requires client-scoped source storage and explicit correlation on the daemon side. Default to daemon-local analysis only for compatible semantic inputs. |
| D. Clients analyze an exported snapshot | With complete descriptors **and** a compatible analyzer, an offline client could reproduce the supported subset. No VM is required for these static features. | Use metadata export as an input to C. Embedding a compiler and resolver in every editor increases upgrade, memory, consistency and conformance costs. An offline snapshot must retain its identity, permissions and freshness. |
| E. Compose existing interfaces | Provides standalone standard-library language features, saved-source selected execution, and direct compile diagnostics. Useful degraded mode for existing installations. | Lowest migration cost. The missing/wrong-arity controls, late execution failure, and lack of target-bound metadata rule it out for selected-runtime claims. Running user code to classify a call would violate the read-only contract. |

## Recommended architecture and invariants

Start with a **runtime-owned, read-only description of the effective environment**. Core owns language rules and registry construction. Other UAPI runtime implementations report which semantics and metadata they support. The daemon owns binding resolution, authorization, cancellation, shared immutable descriptor caches and per-client source analysis. Editors own document versions, applying or discarding responses and presenting the analysis target. The active workspace analysis target defaults to the applied daemon default unless explicitly selected. A per-launch override affects that launch only. Show the distinction if it differs from the analysis context.

```mermaid
flowchart LR
    Host["Effective host registrations and language configuration"] -->|optional UAPI discovery| Native["Native descriptor adapter"]
    Host -->|optional Wire discovery| Remote["Remote descriptor adapter"]
    Native --> Resolve["ferretd runtime resolver"]
    Remote --> Resolve
    Resolve -->|versioned immutable view| Analyze["Core analysis + ferretd language service"]
    LSP["LSP adapter"] -->|caller snapshot| Analyze
    Bridge["Daemon API / bridge"] -->|caller snapshot| Analyze
    Analyze -->|same correlated result| LSP
    Analyze -->|same correlated result| Bridge
    Resolve -->|existing selected binding| Run["Run / Debug"]
```

For an independently managed daemon, show its identity and require opt-in before sending the first unsaved buffer to that daemon, even when analysis stays there. Reattach or replacement invalidates that destination approval. A private editor-managed service and an attached service have different ownership. If analysis is delegated onward, both destinations must match the approved route.

The resolver should expose the provenance, completeness and supported operations for a resolved target before accepting a buffer. For compatible semantics, export authorized descriptors from the host and keep the text at the daemon. A passive snapshot need not keep a VM or a remote execution plan alive. If host-specific resolution or an incompatible language version makes local analysis unreliable, return a precise unsupported/partial result. Full analysis delegated to a host is an optional later capability. Before forwarding any unsaved bytes, display the destination, bind the user's approval to it, and validate that exact binding at dispatch. Replacing the host behind the same name requires fresh approval. A changed catalog on the same approved destination still requires fresh analysis.

```mermaid
sequenceDiagram
    participant E as Editor
    participant A as Daemon analysis service
    participant H as Runtime
    E->>A: Resolve client, workspace and selected target (no buffer)
    A->>H: Discover authorized capabilities and environment revision
    H-->>A: Snapshot scope, completeness and identity
    A-->>E: Resolved target and supported features
    E->>A: Analyze URI, open generation, version, text and expected target
    A->>A: Validate binding and options, analyze without executing FQL
    A-->>E: Result with source and environment identity
    E->>E: Apply only if the document and target are still current
```

```mermaid
sequenceDiagram
    participant E as Editor
    participant A as Analysis service
    E->>A: Analyze buffer v7 for target A
    E->>A: Switch to B while v7 is still open
    E->>E: Clear target-sensitive results
    A->>A: Supersede A; resolve B or report unavailable
    A-->>E: Delayed result for A
    E->>E: Discard A even though v7 matches
    E->>A: Analyze v7 against B
    A-->>E: Return result for B and its current generation
```

```mermaid
flowchart TD
    C1["Client A / URI v1 / target A"] --> A["A's overlay, requests and cancellation"]
    C2["Client B / same URI v1 / target B"] --> B["B's overlay, requests and cancellation"]
    A --> W["Owner-managed shared workspace"]
    B --> W
    A --> MA["Authorized immutable environment A"]
    B --> MB["Authorized immutable environment B"]
    X["Disconnect A"] -->|settle A only| A
```

| Contract | Qualification and acceptance |
| --- | --- |
| 1. Agreement | With equivalent text, effective options and a complete compatible environment, positive/negative resolution agrees with the selected runtime. Dynamic values and arbitrary host effects stay unknown. No guarantee that execution succeeds. |
| 2–3. Exact selection and isolation | Unknown, disconnected, incompatible or unauthorized targets produce explicit outcomes. A named standalone mode may still supply syntax/local-symbol help. Two clients with the same URI, version and different targets must see independent results. |
| 4. Freshness | Correlate request, private source generation and resolved semantic environment. Invalidate on edits, selection, compiler/configuration or catalog changes, replacement, loss, workspace removal and client disconnect. Reject a stale result immediately before publication and application. |
| 5–6. Read-only operation | Counting handlers and unchanged file bytes prove analysis neither invokes user FQL nor saves edits. For hosted analysis, change the default from local to `App`, then replace `App` behind the same name. Assert zero buffer bytes leave before each approval and the expected snapshot arrives afterwards. |
| 7. One semantic implementation | Core owns resolution rules. ferretd owns language projections. Transport adapters normalize ranges and data. Use zero-based lines, zero-based UTF-16 code-unit columns and half-open ranges at analysis interfaces. Producers convert their native offsets against the exact analyzed text. In `🙂abcd` byte range `[4,5)` highlights `a` at UTF-16 `[2,3)`. Preserve the existing portable diagnostic contract. |
| 8. Ownership | Closing a view/disconnecting a client releases its analysis work. The daemon owner retains shared workspaces, native roots and other clients' requests. An analysis request allocates no execution plan, session, debugger or result stream. |
| 9–10. Honest resolution and discovery | Distinguish missing metadata, unsupported discovery, unexposed symbols, explicit `any`, and a definite miss in an authoritative complete scope. Separate names/arity, authored types/docs and optional host analysis capabilities. Clients can inspect which results are authoritative before presenting them. |

**Compatibility.** Keep required `api.Runtime` intact. Extend discovery additively, with old-client/new-host and new-client/old-host replays. Retain Wire handshake `v2` for optional RPCs with compatible framing. An older host's gRPC `UNIMPLEMENTED` means the optional capability is unavailable. Require successful Run on the same logical connection afterward, and require a new capable host to support discovery and Run. Apply the same tests to any future optional hosted-analysis RPC. Changing required handshake fields or semantics needs a separate rollout. Use the daemon API's independent major/minor negotiation. Existing stdio LSP can retain its explicitly identified standalone mode. [Wire handshake][handshake] · [Daemon compatibility][daemon]

## Performance and resource costs

On an Apple M2 Max, macOS arm64, Go 1.27.4, the existing alpha.15 benchmarks produced the following ranges across three 300 ms samples. These are local component costs. They exclude editor transport, network latency and remote catalog serialization. [Benchmark sources][bench] · [Cache benchmark][cachebench]

| Operation | Time/op | Allocated bytes/op |
| --- | ---: | ---: |
| Analyze a new two-line overlay | 42.6–58.0 µs | 15,955–18,940 |
| Diagnostics on the same cached snapshot | 0.641–0.694 µs | 264 |
| Build the complete default function catalog | 2.29–2.57 ms | 1,456,220–1,456,239 |
| Registered-function completion | 219–255 µs | 152,158–153,298 |

```sh
GOWORK=off go test -mod=readonly -run '^$' -benchmem -benchtime=300ms -count=3 \
  -bench '^(BenchmarkDefaultFunctionCatalog|BenchmarkAnalysisCold|BenchmarkAnalysisCacheHit|BenchmarkRegisteredFunctionCompletion)$' ./internal/language
```

Construct catalogs once per immutable authorized environment. Avoid one serialized catalog per keystroke. Check cold service/compiler startup, incremental retention after same-name replacement, large and partially typed buffers, large/paged metadata, repeated edits during uncancellable Core work, and two editors doing Run/Debug plus analysis. Measure elapsed time, bytes, peak/live allocations, in-flight tasks and outstanding connections after cancellation and disconnect. Cap superseded work and schedule it fairly. Choose numeric budgets after measuring representative native and remote workloads.

## Beta disposition, migration and open decisions

| Finding | Recommended disposition |
| --- | --- |
| Registration cannot express authoritative authored signatures or distinguish unknown from explicit `any`. Session scope and language compatibility affect what a descriptor can prove. | **Beta blocker for stabilizing the affected public contracts.** Settle representation, effective scope, completeness and compatibility with the existing registration/API Reference work. This does not gate Beta on a finished editor. |
| Wire documents a zero-based diagnostic column but forwards the Core producer’s one-based column verbatim. Its spans intentionally omit units. | **Beta blocker for freezing coordinate semantics.** Make the published meaning and legacy behavior explicit before promising interoperable ranges. Qualify the fix across existing producers/consumers as part of transport work. [Observed discrepancy](runtime-analysis/core-and-wire.md#diagnostic-coordinate-compatibility) |
| Capability absence, host replacement and revision cannot currently be represented as a reliable semantic identity. | **Beta blocker only for any public discovery or handshake contract being frozen now.** Agree additive capability, identity scope and older-peer behavior. If the existing required interfaces stay extensible and discovery stays experimental, delivery of that optional API can follow Beta. |
| Portable metadata export/discovery, consistent native/Wire answers, client-scoped overlays, resource settlement and stale-result rejection | **Pre-GA requirement** for advertising selected-runtime intelligence. Use an explicitly limited standalone mode for older peers. Shared workspace leases are unnecessary for the proposed client-owned overlay lifetime. |
| Native editor adoption, presentation, saved-source UX and conformance | **Editor-specific improvement.** Make capability claims per integration only after its native acceptance cases pass. |
| Arbitrary remote analysis, richer caches/offline clients, member-call language features | **Post-GA enhancement** unless new evidence proves a required environment cannot be described compatibly. Receiver invocation has its own upstream approval and candidate release. [Gated receiver work][receiver] |

The existing registration design is tracked as Beta P0. Portable and Wire discovery currently have Beta P1 targets. Delivering an optional discovery implementation after Beta would require agreement from those issue owners. This investigation does not reschedule them. [Core registration design](https://github.com/MontFerret/ferret/issues/1102) · [UAPI delivery target](https://github.com/MontFerret/api/issues/6) · [Wire delivery target](https://github.com/MontFerret/wire/issues/21)

The [dependency-ordered issue specifications](runtime-analysis/roadmap.md) identify the owning repositories, interfaces, acceptance cases, regression suites, Beta priorities and recommended implementation effort. Start with descriptor semantics and coordinate compatibility, then qualify native export and Wire parity, integrate ferretd, and migrate the editors against released capabilities.

Maintainers must decide (1) when a host may assert complete/equivalent semantics, particularly for native per-session additions, (2) which metadata is authorized for export and which compiler versions/options support local analysis, (3) the public compatibility commitment and release phase for discovery, and (4) whether any real host requires delegated analysis with unsaved text. Measure cancellation and memory before setting service budgets. Per-launch overrides, standalone degraded UX and the proposed destination-approval flow require editor-owner review. The experiment set qualifies named boundaries and fixtures. It does not establish correctness for every host implementation, platform, optimization setting or future method contract.

[configured]: https://github.com/MontFerret/ferretd/blob/v1.0.0-alpha.15/internal/language/features_test.go#L255
[initiative]: https://github.com/MontFerret/ferret/issues/1101
[receiver]: https://github.com/MontFerret/ferret/issues/1109
[catalog]: https://github.com/MontFerret/ferretd/blob/v1.0.0-alpha.15/internal/runtimes/catalog.go
[bindings]: https://github.com/MontFerret/ferretd/blob/v1.0.0-alpha.15/internal/runtimes/binding.go
[workspace]: https://github.com/MontFerret/ferretd/blob/v1.0.0-alpha.15/internal/workspace/manager.go
[lsp]: https://github.com/MontFerret/ferretd/blob/v1.0.0-alpha.15/cmd/ferretd/lsp.go
[cache]: https://github.com/MontFerret/ferretd/blob/v1.0.0-alpha.15/internal/language/analysis_cache.go
[publish]: https://github.com/MontFerret/ferretd/blob/v1.0.0-alpha.15/internal/lsp/lifecycle.go
[completion]: https://github.com/MontFerret/ferretd/blob/v1.0.0-alpha.15/internal/language/completion.go
[defaultcat]: https://github.com/MontFerret/ferretd/blob/v1.0.0-alpha.15/internal/language/default_catalog.go
[merge]: https://github.com/MontFerret/ferretd/blob/v1.0.0-alpha.15/internal/language/function_catalog_reference.go
[plan]: https://github.com/MontFerret/wire/blob/v1.0.0-alpha.6/proto/ferret/wire/v1/plan.proto
[exec]: https://github.com/MontFerret/ferretd/blob/v1.0.0-alpha.15/internal/exec/manager.go
[dap]: https://github.com/MontFerret/ferretd/blob/v1.0.0-alpha.15/internal/dap/launch.go
[composition]: https://github.com/MontFerret/ferretd/blob/v1.0.0-alpha.15/internal/dap/composition.go
[engine]: https://github.com/MontFerret/ferret/blob/v2.0.0-alpha.63/pkg/engine/engine_host_views.go
[sessionopts]: https://github.com/MontFerret/ferret/blob/v2.0.0-alpha.63/pkg/engine/session_options.go
[daemon]: https://github.com/MontFerret/ferretd/blob/v1.0.0-alpha.15/docs/development/daemon.md#grpc-services-and-compatibility
[handshake]: https://github.com/MontFerret/wire/blob/v1.0.0-alpha.6/proto/ferret/wire/v1/runtime.proto
[bench]: https://github.com/MontFerret/ferretd/blob/v1.0.0-alpha.15/internal/language/function_catalog_benchmark_test.go
[cachebench]: https://github.com/MontFerret/ferretd/blob/v1.0.0-alpha.15/internal/language/analysis_cache_test.go
