# What the compiler knows about the selected runtime

The same host call can produce a clean compiler snapshot and a reusable plan in two environments, then succeed in only one. The first observable difference in the public execution probe was the terminal output. An engine also supports session-specific callable registrations, so even an accurate engine-level registry can describe only part of a native embedder's execution context.

## Evidence and replay

The probe uses a default engine and an App engine with one additional unary identity function. It runs against the native UAPI adapter for each and against the same App engine through the production Wire server, gRPC serialization and Wire client over a local in-memory listener. It reuses the Editorium execution fixture and submits all five strings as in-memory sources named `overlay.fql`. There is no workspace registration on this host protocol. A separate native case exercises two sessions of one compiled plan. [Probe](../../../fixtures/investigations/runtime-analysis/core/runtime_test.go) · [Shared source](../../../fixtures/conformance/execution/wire.fql) · [Fixture dependencies](../../../fixtures/wire-host/go.mod)

| Input | Core analysis | Default UAPI | App UAPI | App over Wire |
| --- | --- | --- | --- | --- |
| `RETURN math::abs(-1)` | One host call, zero diagnostics | `1` | `1` | `1` |
| `RETURN DEMO::IDENTITY(73)` | One host call, zero diagnostics | Unresolved function | `73` | `73` |
| `RETURN DEMO::MISSING(73)` | One host call, zero diagnostics | Unresolved function | Unresolved function | Unresolved function |
| `RETURN DEMO::IDENTITY(73, 74)` | One host call, zero diagnostics | Unresolved function | Invalid number of arguments | Invalid number of arguments |
| `RETURN (` | Partial snapshot, one syntax diagnostic | Compile error | Compile error | Compile error |

The first four cases all succeeded at `Compile`, `NewSession` and `Session.Run`. The table gives the output or diagnostic from `Collect`. Execution is eager. A returned output handle represents admission, and its consumer observes the terminal outcome. Wire's top-level execution failure read `runtime operation failed`. Its structured diagnostic preserved the specific missing-function or wrong-arity message. For the incomplete source, Wire's top-level compile error read `compilation failed`. All three adapters carried `SyntaxError`, `Unclosed parenthesized expression`, source `overlay.fql`, line 1, column 9 and a zero-width span at offset 8. Wire carries producer-defined span units, so a client must map coordinates using the producer and source conventions. [Diagnostic contract][uapi-diagnostics] · [Wire source][wire-source] · [Output lifecycle][uapi-runtime]

For the four complete sources Core reported `CallKindHost`, canonical lowercase qualified identity, actual argument count and no source declaration target. Thus even the documented `math::abs` follows the host-call path here. Lexical compiler intrinsics and declared FQL functions have distinct call kinds. VM warmup binds host calls against the effective environment, checks arity, and rebinds when the registry object changes. Comparing only successful compilation or successful output-handle creation would miss every functional discrepancy in the table. [Core call facts][core-analysis] · [VM binding][warmup]

On **one engine and one plan**, two native sessions supplied `PROBE_ONLY/0` through `WithEnvironmentOptions(vm.WithFunctionsRegistrar(...))`. They returned `31` and `47` respectively. The engine registry still reported the name absent after each execution. A plain UAPI session on that engine reported an unresolved function. The public VM options also accept prebuilt functions and namespaces. Portable UAPI session options carry parameters, output content type and filesystem root. The native UAPI adapter exposes no setter for a VM function registrar, and Wire serializes the portable session fields. A custom runtime can still impose its own host-side policy. Editable buffers can target a declared invocation profile only to the extent that the host describes its effective registrations. [Native session options][session-options] · [VM environment options][vm-options] · [UAPI setters][api-options] · [Adapter][adapter-options]

These results matched on macOS arm64 with Go 1.27.4 using the following revision sets.

| Source | Release or pin exercised | Development comparison |
| --- | --- | --- |
| Core | `v2.0.0-alpha.63` at `6d70e9c3e4fdd9bbc642c137b2fe84ec04b5082f` | Probe replayed with `dead18b06ddfe8da6e3587850882f975d01af9d4`. Compiler internals changed in this range. |
| UAPI | `MontFerret/api v1.0.0-alpha.22` at `b92c0fb17a82eee79763b65ca934a41c69855f19` | [Upstream comparison](https://github.com/MontFerret/api/compare/v1.0.0-alpha.22...b6dda19a4609eec6038f081c724112701cd15d7f) changes contributor documentation only. |
| Wire | `v1.0.0-alpha.6` at `6acea8c3b8fe11eb20b0ae514205f61f8b15dc0a` | [Upstream comparison](https://github.com/MontFerret/wire/compare/v1.0.0-alpha.6...51a382ef644cac4991f8210d70cb9865383132de) changes documentation only. |
| Lab | CLI built from `v2.0.0-alpha.37` at `768e1aeb1802dd6938088eb6e2235735375db054` | [Upstream comparison](https://github.com/MontFerret/lab/compare/v2.0.0-alpha.37...8d3706c8dea1acba0530a341b5d7c808abc93a83) changes documentation only. Lab's own go.mod pins Core alpha.62, UAPI alpha.21 and Wire alpha.4. |

Run the first command from the Editorium root with the fixture module and no Go workspace overrides. The second block needs a sibling Ferret checkout containing the stated commit. It extracts its committed source and uses a private copy of the fixture's dependency manifest.

```sh
(cd fixtures/wire-host && GOWORK=off go test -count=1 -timeout 45s -v ../investigations/runtime-analysis/core/runtime_test.go)
```

```sh
(
  set -e
  scratch=$(mktemp -d)
  trap 'rm -rf "$scratch"' EXIT
  mkdir "$scratch/core"
  git -C ../ferret archive dead18b06ddfe8da6e3587850882f975d01af9d4 | tar -x -C "$scratch/core"
  cp fixtures/wire-host/go.mod "$scratch/dev.mod"
  cp fixtures/wire-host/go.sum "$scratch/dev.sum"
  cd fixtures/wire-host
  export GOWORK=off
  go mod edit -modfile="$scratch/dev.mod" -replace="github.com/MontFerret/ferret/v2=$scratch/core"
  go test -modfile="$scratch/dev.mod" -count=1 -timeout 45s -v ../investigations/runtime-analysis/core/runtime_test.go
)
```

Both test commands passed the five inputs on three runtime paths and the separate session-override case. They exercise these registries and call forms. They do not qualify every host, language construct or concurrent client.

## Semantic inputs and ownership

| Input | Who owns it today | What analysis can use |
| --- | --- | --- |
| Compiler language revision, optimization and debug options | Core compiler and engine. The engine applies module/compile hooks, defaults plans to full optimization and supports debug compilation. | `Compiler.Analyze` reuses the frontend with optimization disabled and debug info off. It accepts only a named source. It never calls the engine's compile hooks. Record relevant options and the language build when comparing semantic results. [Compiler][compiler] · [Engine plan construction][engine-compile] |
| Declarations, aliases, scopes, call sites and static types | Core frontend owns lexical facts. `USE … AS …` can qualify a host call without proving the host exports it. FQL UDF parameters and local symbol IDs belong to the source snapshot. | Immutable partial snapshots expose tokens, lexical declarations, visible symbols, references, calls, byte spans and expression type facts, including dynamic `Any` and unestablished `Unknown`. Client queries can use these to locate a cursor and scope. They do not yield authored host signatures or a finished completion list. [Analysis accessors][analysis-accessors] · [Call and alias tests][core-analysis] |
| Standard library, extensions, qualified names, overloads, runtime modules | Engine bootstraps its configured stdlib, modules and host registrars. The finalized function registry exposes sorted qualified names, fixed arity collections 0–4, a variadic collection and a hash over names and arities. Session options may add definitions. | Names and supported fixed arities can be inspected in-process without invoking handlers. Native handler implementations, parameter names/types, return constraints, documentation, deprecation, variadic bounds and nominal receivers cannot all be recovered from the registry. The hash covers neither authored metadata nor host replacement. Initializing modules or invoking compile hooks can run host code. [Bootstrap][engine] · [Function registry][registry] · [Session options][session-options] |
| Function reference, completion and hover | ferretd's language catalog separately builds `stdlib.Full()`, collects the runtime arity indexes and joins the embedded API Reference by normalized name. It retains executable entries with fallback signatures and warns about reference-only/runtime-only discrepancies. | Its projections supply context-sensitive candidates, signature help and documentation where known. A local catalog builder already exists. Current UAPI/Wire cannot supply the effective registry of an arbitrary external host. Names alone cannot establish type or documentation completeness. [Default catalog][catalog] · [Index][catalog-index] · [Reference merge][catalog-reference] |
| Workspace, host services and execution-only values | ferretd manages registered document roots. Core `source.Source` holds name/text, with no workspace resolver argument to `Analyze`. The engine configures modules, codecs, FS/network and session limits; sessions add parameter values, policy and resources. | Include language-facing capabilities and any resolution/configuration inputs that change meaning. Static inspection can describe an exposed function even if a particular FS/network operation will later be denied. Live credentials, parameter values, files, sockets, callback bodies, debug state and execution results are unnecessary for namespace/signature lookup. Dynamic types and policy-dependent behavior can remain unknown. [Engine configuration][engine-config] · [Core compiler][compiler] |

Core documents concurrent use of its immutable compiler, including `Analyze`. Compile observes a non-nil context between phases. Analyze internally starts a background context and can return partial results with diagnostics for invalid or empty source. It has no caller cancellation, external catalog/version argument or guarantee to stop within a specified time. A language-service waiter can detach while parsing continues. Hosts promising bounded concurrent analysis must bound admitted work and retained results. Publishing a versioned metadata view could avoid recreating the engine, running hooks or invoking application code on an edit. The final cost depends on catalog size, ownership of cached copies and frequency of document and environment changes. [Core compiler][compiler] · [Daemon analysis cache][analysis-cache]

## Public contracts and transport boundaries

| Operation | Existing support and identity | Consequence for language consumers |
| --- | --- | --- |
| Choose and identify a runtime | Each UAPI runtime object targets its implementation and reports its version. A Wire logical connection scopes plans, executions and debug resources to the hosting server. Connect can return optional host-supplied name/version/instance ID as well as the hosted api.Runtime version. ferretd's independent daemon API owns named selectors and workspace registrations. | A connection ID scopes resources. A display name or implementation version cannot distinguish two equal-version catalogs or same-name host replacements. There is no semantic revision or change event. [Runtime][uapi-runtime] · [Wire connection][wire-runtime] |
| Compile unsaved source | UAPI accepts a name and full source content. Wire accepts a semantic name and nonempty content, with optional optimization, and allocates a connection-owned plan on success. Compile errors preserve portable classifications, annotations and ranges. | Direct host compilation can check drafts without saving/executing FQL. Treat host hooks as part of that operation. A successful plan exposes parameters, carries cleanup obligations, and proves little about host availability. The editor-to-ferretd execution API consumes a registered saved document. Neither the Wire plan nor the source pairs an editor document revision with a semantic revision. [Wire plans][wire-plan] · [Wire source][wire-source] · [UAPI plan][uapi-plan] |
| Execute, debug and cancel | UAPI `Run`, `Compile`, `CompileDebug`, sessions and output consumption have caller contexts and explicit ownership. Wire distinguishes close/release and tracks related resources under the connection. | Preserve independent request cancellation and compatibility with ongoing execution/debugging. Neither an execution plan nor live debugger state provides a language-analysis context. Closing a logical connection tears down its owned resources. Releasing it for each superseded keystroke would disrupt other work on it. [Wire plans][wire-plan] · [Wire runtime service][wire-service] |
| Discover language operations | Core's registry is accessible through native embedding. UAPI Runtime and Wire's runtime/plan/session services expose no catalog listing, signature, type, completion, source overlay or analysis operations. The handshake checks exact protocol revision and framing. | Arbitrary legacy peers cannot opt into analysis merely because a method was added to a newer client. Qualify old/new connectivity and protocol fallback separately from language features. Missing discovery must remain distinguishable from an empty, complete catalog. [UAPI Runtime][uapi-runtime] · [Wire handshake][handshake] |

### Diagnostic coordinate compatibility

For the eight ASCII bytes in `RETURN (`, Core UAPI and the real Wire round-trip both reported line 1, **column 9**, and span `[8,8)` at EOF. Wire alpha.6 specifies one-based lines and **zero-based columns**. Its gRPC converter copies the producer column verbatim. On this source a consumer following the schema expects column 8. This is a reproduced contract discrepancy independent of Unicode. Wire separately leaves **span offset units** producer-defined. ferretd maps those spans as byte offsets against the source, so a different host emitting UTF-16 offsets could highlight the wrong character. That second case is a source-inspected interoperability risk. The pinned Core-produced span mapped correctly in the Unicode controls. [Wire coordinate definitions][wire-source] · [Wire serialization](https://github.com/MontFerret/wire/blob/v1.0.0-alpha.6/server/internal/grpcserver/source_conversion.go) · [ferretd mapping](https://github.com/MontFerret/ferretd/blob/v1.0.0-alpha.15/internal/diagnostic/error_extraction.go) · [Unicode controls](daemon-evidence.md)

## Lab as an independent consumer

Lab's CLI chooses a runtime from `--runtime` or its environment, with builtin, loopback Wire and HTTP(S) adapters. Its runner reads FQL files or suite scripts and supplies named source to UAPI. For one invocation it calls `Run`. When repetitions or retries enable plan reuse it caches plans by source within the case and creates fresh sessions. Its HTTP adapter explicitly rejects reusable compilation and the executor can fall back to one-shot Run. Lab waits for terminal output. It offers no editor overlay, completion or runtime catalog consumer. This makes the CLI a separate compatibility target when changing portable discovery. [CLI flags](https://github.com/MontFerret/lab/blob/v2.0.0-alpha.37/cmd/runtime_flags.go) · [Runner](https://github.com/MontFerret/lab/blob/v2.0.0-alpha.37/pkg/runner/runner.go) · [Executor](https://github.com/MontFerret/lab/blob/v2.0.0-alpha.37/pkg/testing/executor.go) · [HTTP adapter](https://github.com/MontFerret/lab/blob/v2.0.0-alpha.37/pkg/runtime/remote.go)

Build the Lab release in a clean directory from the Editorium root, using a sibling Lab checkout that contains the tag. The standard file produced one pass. Running the Editorium fixture with builtin produced one failure, exit 1, `unresolved function`.

```sh
lab_run=$(mktemp -d)
trap 'rm -rf "$lab_run"' EXIT
mkdir "$lab_run/src"
git -C ../lab archive v2.0.0-alpha.37 | tar -x -C "$lab_run/src"
(cd "$lab_run/src" && GOWORK=off go build -mod=readonly -o "$lab_run/lab" .)
printf 'RETURN math::abs(-1)\n' > "$lab_run/standard.fql"
"$lab_run/lab" run --runtime=builtin --timeout=5 --reporter=simple "$lab_run/standard.fql"
"$lab_run/lab" run --runtime=builtin --timeout=5 --reporter=simple fixtures/conformance/execution/wire.fql
```

We also started the actual Editorium Wire fixture on loopback with stdin held open. In a second terminal, substituting its emitted port, the Lab client exited 1 with `unsupported Wire protocol revision` before running the source. Closing fixture stdin stopped the server. This is an observed compatibility boundary between Lab's alpha.4 Wire client and the alpha.6 host, independent of the identical custom-source spelling.

```sh
# Terminal A, from Editorium
(cd fixtures/wire-host && GOWORK=off go run .)
# Terminal B, with the lab_run value from the build and the port printed in A
"$lab_run/lab" run --runtime="wire+tcp://127.0.0.1:$port" --timeout=5 --reporter=simple fixtures/conformance/execution/wire.fql
```

## Existing design work

At the audited Core development revision, the Beta resource-ownership specification proposes a scoped `CallContext` for execution and a future distinct receiver argument. Neither is an explicit user-visible FQL parameter. Project this information from declarations. Discovering a signature must not create a resource owner, call a registrar with side effects, or invoke an application function. The alpha.63 fixture uses the shipped `context.Context` function signatures. [Development specification](https://github.com/MontFerret/ferret/blob/dead18b06ddfe8da6e3587850882f975d01af9d4/docs/maintainers/architecture/resource-ownership.md#runtime-and-sdk-interface)

Ferret already tracks declaration-driven function registration, immutable invocation indexes, SDK metadata, linking/fingerprints, published reference generation and native UAPI discovery. The proposed declarations can supply optional names, input/return types, bounds and documentation once the owning projects stabilize their contracts. Portable catalog and Wire discovery have existing proposals. Coordinate their completeness/versioning decisions with language-service needs. Consumers need a way to identify legacy or partial metadata even if only a subset of modules supplies authored signatures. [Core initiative](https://github.com/MontFerret/ferret/issues/1101) · [Portable discovery](https://github.com/MontFerret/api/issues/6) · [Wire discovery](https://github.com/MontFerret/wire/issues/21) · [Editor consumer work](https://github.com/MontFerret/editorium/issues/37)

The open receiver design distinguishes a namespace-owned function from a type-owned method. Nominal receiver identity, method ownership, explicit parameter arity excluding receiver/context, and property versus invocation syntax affect future catalog compatibility. Current Core source member access and qualified function calls do not establish that proposed method registration or receiver-specific signatures exist. The issue owners target compatibility-affecting design decisions before Beta and explicitly gate implementation separately as a 2.1 candidate. [Receiver design](https://github.com/MontFerret/ferret/issues/1103) · [Gated implementation](https://github.com/MontFerret/ferret/issues/1109) · [Reference schema](https://github.com/MontFerret/specs/issues/1)

[compiler]: https://github.com/MontFerret/ferret/blob/v2.0.0-alpha.63/pkg/compiler/compiler.go
[analysis-accessors]: https://github.com/MontFerret/ferret/blob/v2.0.0-alpha.63/pkg/compiler/analysis.go
[core-analysis]: https://github.com/MontFerret/ferret/blob/v2.0.0-alpha.63/pkg/compiler/analysis_test.go
[engine]: https://github.com/MontFerret/ferret/blob/v2.0.0-alpha.63/pkg/engine/engine.go
[engine-config]: https://github.com/MontFerret/ferret/blob/v2.0.0-alpha.63/pkg/engine/engine_config.go
[engine-compile]: https://github.com/MontFerret/ferret/blob/v2.0.0-alpha.63/pkg/engine/engine_compile.go
[registry]: https://github.com/MontFerret/ferret/blob/v2.0.0-alpha.63/pkg/runtime/function_registry.go
[warmup]: https://github.com/MontFerret/ferret/blob/v2.0.0-alpha.63/pkg/vm/warmup.go
[session-options]: https://github.com/MontFerret/ferret/blob/v2.0.0-alpha.63/pkg/engine/session_options.go
[vm-options]: https://github.com/MontFerret/ferret/blob/v2.0.0-alpha.63/pkg/vm/env_options.go
[adapter-options]: https://github.com/MontFerret/ferret/blob/v2.0.0-alpha.63/uapi/session_options.go
[api-options]: https://github.com/MontFerret/api/blob/v1.0.0-alpha.22/options.go
[uapi-runtime]: https://github.com/MontFerret/api/blob/v1.0.0-alpha.22/runtime.go
[uapi-plan]: https://github.com/MontFerret/api/blob/v1.0.0-alpha.22/plan.go
[uapi-diagnostics]: https://github.com/MontFerret/api/blob/v1.0.0-alpha.22/diagnostics/diagnostic.go
[wire-runtime]: https://github.com/MontFerret/wire/blob/v1.0.0-alpha.6/proto/ferret/wire/v1/runtime.proto
[wire-service]: https://github.com/MontFerret/wire/blob/v1.0.0-alpha.6/proto/ferret/wire/v1/runtime_service.proto
[wire-plan]: https://github.com/MontFerret/wire/blob/v1.0.0-alpha.6/proto/ferret/wire/v1/plan.proto
[wire-source]: https://github.com/MontFerret/wire/blob/v1.0.0-alpha.6/proto/ferret/wire/v1/source.proto
[handshake]: https://github.com/MontFerret/wire/blob/v1.0.0-alpha.6/server/internal/grpcserver/runtime_service.go
[catalog]: https://github.com/MontFerret/ferretd/blob/v1.0.0-alpha.15/internal/language/default_catalog.go
[catalog-index]: https://github.com/MontFerret/ferretd/blob/v1.0.0-alpha.15/internal/language/function_catalog.go
[catalog-reference]: https://github.com/MontFerret/ferretd/blob/v1.0.0-alpha.15/internal/language/function_catalog_reference.go
[analysis-cache]: https://github.com/MontFerret/ferretd/blob/v1.0.0-alpha.15/internal/language/analysis_cache.go
