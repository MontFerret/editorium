# Editorium conformance testing

The shared conformance suite covers language, debugging, execution, and runtime management against the production VS Code and JetBrains integrations. Go owns the fixtures, expected observations, deadlines and assertions. Each case opens a fresh native editor host and workspace.

The [runtime-aware language investigation](runtime-aware-language-analysis.md) exercises language requests and selected-runtime execution in the same editor session. It records the current behavior and the proposed regression cases for adopting runtime metadata.

The experimental Vim integration qualifies the shared language, runtime, execution, and
debugger cases in console Vim. Its dedicated CI report also checks native tests and
installed static and runtime ZIPs.

The original 44-contract audit covered commit `66f68f1`. Its native test references remain in the inventory below. The debugger and language qualification records identify the builds and hosts used for shared testing.

## Architecture at a glance

Each selected case runs independently in a fresh native editor host. The branches below represent alternative attempts, not a shared editor session or Wire application.

```mermaid
flowchart TD
    CLI["make test · SUITE=conformance"] --> Go["Go runner: catalog, scenarios, assertions, deadlines"]
    Go --> VS["VS Code attempt: Mocha host and native driver"]
    Go --> JB["JetBrains attempt: Gradle platform test and native driver"]
    Go --> VI["Vim attempt: console Vim and native driver"]
    subgraph V["Isolated VS Code attempt"]
        VS --> VP["Production extension and editor APIs"]
        VP --> VD["Pinned ferretd"]
        VD --> VW["Wire fixture, if required"]
    end
    VI --> VIP["Production Vim runtime files"]
    subgraph J["Isolated JetBrains attempt"]
        JB --> JP["Production plugin and IDE APIs"]
        JP --> JD["Pinned ferretd"]
        JD --> JW["Wire fixture, if required"]
    end
    VS -.->|Native observations| Go
    JB -.->|Native observations| Go
    VI -.->|Native observations| Go
    VW -.->|Fixture events| Go
    JW -.->|Fixture events| Go
    Go --> E["Per-attempt results, traces, logs and cleanup evidence"]
```

The Go runner owns the expectations and fixture lifecycle. The authenticated loopback bridge carries native actions and observations; production integrations continue to communicate with the daemon through their normal paths. The drivers do not substitute direct protocol requests for editor gestures.

## Running the shared cases

```sh
make test SUITE=conformance CASE=language
make test vscode SUITE=conformance CASE=language
make test jetbrains SUITE=conformance CASE=language.diagnostics
make test vim SUITE=conformance CASE=language
make test SUITE=conformance CASE=debugger
make test vscode SUITE=conformance CASE=debugger
make test jetbrains SUITE=conformance CASE=debugger.lazy-pages.wire
make test SUITE=conformance CASE=execution
make test vscode SUITE=conformance CASE=execution
make test jetbrains SUITE=conformance CASE=execution.cancel
make test SUITE=conformance CASE=runtime
make test vscode SUITE=conformance CASE=runtime
make test jetbrains SUITE=conformance CASE=runtime
make test SUITE=conformance
```

The catalog accepts a case ID or complete dot-delimited domain prefix. An unknown suite or empty selection fails. Unscoped commands select VS Code and JetBrains. A failed case leaves sibling subtests eligible to run. Observation is active for both production editors. Ordinary tests retain the existing native gate during observation. Use `SUITE=native` to explicitly select the native suite.

Each Go run writes an expected `plan.json` under `.dist/conformance/<run>/`. Attempts live under `results/<worker>/<attempt>/` and retain `result.json`, editor output, the authenticated bridge trace, fixture traces, and available native logs. Results identify the observed editor build, platform, revision, profile, duration, phase, and cleanup. Daemon-backed workers also record the daemon archive and digest. The bridge trace omits the authentication token. The local `report/` directory contains the same four report files as CI. Historical attempt directories retain their original evidence format. [Case registry](../../tools/editorium/internal/conformance/catalog.go) · [Worker](../../tools/editorium/conformance_worker.go)

### Vim driver

The shared runner drives classic Vim in silent Ex mode with an isolated
configuration. Its adapter drives Vim’s completion, commands, popups, location
lists, and semantic text properties and reads the actual buffers and run
observations. The runner provides the pinned executable and Wire fixtures,
checks process exits, and verifies Wire release receipts. Installed tests open
the downloaded ZIPs in isolated package directories and record the ZIP digest,
candidate, bundled language feature and cleanup checks, local Run, Wire
cancellation, and successful, stopped and failed debugger sessions.

Vim requires the shared language, runtime, execution and debugger contracts,
including mixed Run and Debug operations, Wire provider pagination and host
loss. Its Vim-only transport fixtures inject a catalog failure on the live
daemon and delay a genuine page response across stops. The driver operates
production commands, signs and scratch-buffer rows. For inspection cancellation
the Wire fixture holds the provider request while Vim dismisses the view.
The runner checks interruption, provider read counts and subsequent inspection.
The Vim profile has no accepted shared coverage gaps. Desktop gap decisions
retain their editor-specific policy.

The profile remains experimental. Its dedicated PR report includes the
Linux amd64, macOS arm64, and Windows amd64 workers. Focused static
recognition can run without a daemon. The full suite binds native and shared
results to the pinned daemon artifact and preserves editor, bridge, Wire,
and cleanup evidence. Production admission and release retain their
existing editor scope. [Vim guide](../../extensions/vim/README.md)

## Existing test environments

| Environment | Entry, observation, and teardown |
| --- | --- |
| Repository tooling | Unscoped `make test` runs the Go tooling tests and then the integrations. Selecting an editor dispatches only its tests. The catalog is a validated name list with centralized dispatch to editor-specific functions. Both test adapters sync the pinned schemas and check generated clients. VS Code stages its target daemon and builds a temporary Wire host. JetBrains acquires the host-platform daemon, then invokes separate Gradle tasks. [Makefile][make] · [Catalog][catalog] · [VS Code adapter][v-adapter] · [JetBrains adapter][j-adapter] |
| VS Code extension host | The test CLI launches VS Code 1.95 with disposable user-data and extensions directories and a two-folder workspace. Even the Mocha `unit` label runs inside an extension host. Some cases open real documents, others construct a component with fakes. The integration label supplies the pinned binary and a real Wire host. Wire tests restore settings, remove breakpoints, stop sessions, await child closure, close tabs, and delete temporary trees. Mocha has 20/60-second unit/integration defaults. Individual event waits have shorter deadlines and include observation history. [CLI profiles][v-cli] · [Workspace][v-workspace] · [Wire suite][v-wire] · [Debug observer][v-observer] |
| VS Code workbench | Tests use the registered commands, document APIs, breakpoints, and debug-session events. A tracker records traffic actually exchanged with the editor. The Variables and Watch tests attach Playwright to the isolated Electron renderer, click tree nodes, and inspect rows or the resulting editor-issued page requests. A held reply lets a step overtake a pending expansion. A child-process observer tracks actual close separately from the editor termination event. [Workbench trees][v-view] · [Reply gate][v-gate] · [Process observer][v-process] |
| JetBrains unit and platform | Gradle `test` excludes the real-daemon category. JUnit, light platform fixtures, and heavy project fixtures cover pure Kotlin, registered extension points, settings controls, XDebugger models, and Swing trees. A real component may still use a fake daemon or a controlled LSP4J peer. Tests pump the IDE event queue, await callbacks, and dispose services and UI resources under a project or test disposable. [Gradle tasks][j-gradle] · [Runtime picker][j-picker] · [Inspection tree][j-tree] |
| JetBrains real processes | `ferretdIntegrationTest` builds the fixture, checks the API/Core/Wire modules linked into host and daemon, and runs the live category without reusing cached test results. Some tests construct the production execution client or DAP session directly. Others launch the registered ProgramRunner, find the XDebugSession by its process handler, and read the selected frame, XValue callbacks, or attached console. Native tests can replace project services to supply the pinned executable or capture a Process. Bounded waits dispatch IDE events. Teardown cancels scopes, stops owned children, removes breakpoints and run content, and drains callbacks. [Execution harness][j-real-run] · [DAP harness][j-real-dap] · [Native launcher][j-launch] · [Hosted inspection][j-hosted-debug] |
| Installed distributions | The VSIX harness installs into a clean stable VS Code profile, clears the binary override, opens invalid FQL, and waits for diagnostics. The distribution workflow runs this on Linux x64. JetBrains CI checks the universal ZIP, libraries, six daemon payloads, and the current-host executable. Its installed-IDE smoke has a separate procedure and dated evidence. Plugin Verifier checks compatibility. [Installed harness][v-installed-script] · [Installed test][v-installed] · [JetBrains package validator][j-package] · [Packaged IDE procedure][j-smoke] |

**Qualification today.** Both validation workflows run their full editor suite on Ubuntu 24.04, macOS 26, and Windows 2025 with fail-fast disabled. VS Code uses Xvfb on Linux and packages six target-specific VSIX files. JetBrains builds and checks one universal ZIP on Linux and retains test reports on failure. Local release qualification runs the editor tests and package checks. Tagged builds reuse the corresponding validation workflow. JetBrains strict qualification enables passive suspended-host-loss testing before signing. Recovery uses previously published assets. [Local qualification][release] · [VS Code validation][v-ci] · [JetBrains validation][j-ci] · [VS Code release][v-release] · [JetBrains release][j-release]

**Evidence of execution.** On November 30, 2026, on macOS arm64, the Go catalog selection test passed. After `npm run compile`, the VS Code 1.95 integration runner passed two individual `--grep` selections, “uses F5, the picker and explicit overrides” and “opens virtual groups and follows unknown continuations,” with `--forbid-pending --fail-zero`. Gradle's `ferretdIntegrationTest --tests '*FerretNativeInspectionIntegrationTest.testHostedNativeDebugInspectsStepsAndReleasesApplication'` passed against the pinned executable. JUnit reported one test and zero failures, errors, or skips. Gradle needed to resolve a missing dependency after an offline attempt. IntelliJ logged a disposed-project exception during teardown. [Catalog test][catalog-test] · [F5 case][v-f5] · [Virtual groups case][v-groups] · [Native inspection case][j-hosted-debug]

The November 28 record reports 217 VS Code unit and 45 integration cases, a daemon transport smoke, and 242 JetBrains unit/platform and 51 real-process cases. It also records installed VSIX and GoLand ZIP inspection on macOS arm64. Those are historical results for the cited build. The November 30 checks sampled development hosts. A fresh installed-editor run and fresh Linux/Windows results were outside that sample. [Validation record][record]

## Behavioral coverage inventory

The IDs below identify the 44 behavioral contracts. Each linked test points to the action or assertion relevant to that row. **Editor** means the test drives an editor API, command, or UI with the production behavior relevant to that assertion. **Platform** uses a real platform object with controlled dependencies. **Component** calls production adapter/client code below the normal editor entry point, sometimes against real processes. **Protocol** issues an explicit protocol request. **Unit** uses isolated logic or fakes. **Installed** runs the installed artifact. **Docs** identifies a documented expectation where the audit found no comparable automated action. A source reference establishes implemented coverage. Dated results above establish what ran.

### Language

| Contract and expected observation | VS Code evidence | JetBrains evidence | Shared testing decision |
| --- | --- | --- | --- |
| `language.file-recognition` — opening a saved .fql file identifies Ferret | Editor [document and activation][v-recognition] | Platform [registered file type and actual file][j-recognition] | Shared. Existing, created, nested and reopened files expose their native classification. An unrelated text file leaves the LSP idle. Keep file-type registration and activation wiring native. |
| `language.highlighting` — a fixture exposes meaningful token distinctions | Unit [TextMate scopes][v-grammar], Editor [nonempty semantic tokens][v-caps] | Docs [language support][j-language], no matching token or rendered-color assertion located | Shared. Five fixed spans expose native semantic categories for a keyword, string, number, comment and identifier. Keep TextMate fallback scopes and theme-specific rendering native. |
| `language.diagnostics` — an error is associated with the invalid document and span | Editor [diagnostic event][v-diag], Installed [invalid file][v-installed] | Platform [descriptor selected][j-lsp-provider], Docs [native diagnostics][j-language] | Shared. Completed clean analysis, syntax-error severity and exact UTF-16 span, replacement, clearing, and document isolation. Keep installed VSIX activation evidence. |
| `language.completion` — the declared local appears at the cursor | Editor [completion includes value][v-caps] | Docs [native completion][j-language] | Shared. Keyword, standard function, qualified function and unsaved local appear through native completion. The editor accepts a keyword into the dirty buffer. |
| `language.hover` — hovering the target produces information about that symbol | Editor [nonempty hover][v-caps] | Docs [native hover][j-language] | Shared. Check standard-function documentation and a user-defined function signature through hover or Quick Documentation. |
| `language.definition` — navigation reaches the declaration in the source | Editor [definition provider][v-caps] | Docs [same-document navigation][j-language] | Shared in `language.hover`. Navigate from a use to the declaration in the same file and verify its path and position. |
| `language.signature` — a call site shows the declared function signature | Editor [signature help for add(left, right)][v-caps] | Native Parameter Info with a correlated LSP reply | Shared. Assert a documented standard function and an unsaved declaration’s signature. Required for Vim and optional in the desktop profiles. |
| `language.document-symbols` — an outline includes a declaration from the open file | Editor [nonempty document symbols][v-caps] | Native File Structure model and navigation | Shared. Verify the outline updates after an unsaved edit and navigates to the current declaration. Required for Vim and optional in the desktop profiles. |
| `language.format` — formatting uses the dirty buffer and preserves its edits | Editor [dirty document and format on save][v-format] | Platform [formatter routing][j-lsp-format] | Shared. Assert complete saved and dirty buffer text, idempotence, disk bytes and sibling isolation. Keep editor-specific routing and format-on-save tests. |
| `language.document-sync` — the next language action sees the latest unsaved revision | Editor [two unsaved replacements][v-format] | Platform [file eligibility][j-lsp-provider], Docs [LSP integration][j-language] | Shared in `language.diagnostics`. Whole-buffer and ranged edits, a multiline replacement, an astral character before an error, and save/close/reopen. Completion also checks a non-BMP cursor. |
| `language.lifecycle` — analysis becomes available after opening an eligible file and recovers after restart | Unit [restart serialization][v-lsp-restart], Editor [explicit restart then diagnostics][v-diag] | Platform [starter receives a descriptor][j-lsp-provider] and [startup error][j-lsp-binary] | Shared. Lazy first analysis, explicit restart, dirty-document continuity, observed process loss, native failure state, recovery and independent process exit during workspace disposal. Keep serialization and startup-error regressions native. |

### Execution

| Contract and expected observation | VS Code evidence | JetBrains evidence | Shared testing decision |
| --- | --- | --- | --- |
| `execution.local` — Run shows the result of the saved local query | Editor [Run and output on local][v-directory] | Editor [explicit local Run][j-hosted-run] | Shared in `execution.local`. Verify Run after a live edit and the subsequent reuse of the file. |
| `execution.wire` — a function supplied by the external application executes | Editor [hosted Run and surviving bindings][v-survivors] | Editor [hosted Run console][j-hosted-run] | Shared in `execution.wire`. Match compile, Run invocation, and release to one Wire connection. |
| `execution.bindings` — JSON parameters retain names and value types | Component [resource settings and literal toJSON][v-bind] | Editor [typed object in console][j-hosted-run], Component [all parameter types][j-bind] | Shared in `execution.bindings` on both runtimes, including nested values, null, false, and the numeric/string distinction. |
| `execution.working-directory` — source resolves in the compilation workspace and file reads use the runtime root | Editor [two workspace roots, local and Wire overrides][v-directory] | Component [application and override markers][j-directory] | Shared in `execution.working-directory`. Keep host-specific path rejection native. |
| `execution.result` — output and completion distinguish JSON null, absent output, and a typed value | Component [real execution and captured feedback][v-errors], Unit [empty output][v-empty] | Editor [console JSON][j-hosted-run], Unit [empty and literal null][j-empty] | Shared in `execution.result`. The pinned runtime's no-return program yields literal null. The empty-output boundary retains native coverage. |
| `execution.compile-failure` — invalid source yields a compilation error with a source location | Component [rejected compile and feedback][v-errors] | Component [syntax and workspace errors][j-errors] | Shared in `execution.compile-failure`. Check the local diagnostic location and independent Wire release on failed compilation. |
| `execution.runtime-failure` — a valid program that fails reports a failed Run and diagnostic | Component [missing bindings and ranges][v-errors] | Component [runtime and missing-parameter errors][j-errors] | Shared in `execution.runtime-failure`. Keep console styling and error widgets native. |
| `execution.cancel` — stopping an admitted Run ends its work and releases its binding | Editor [Stop while compile is held][v-stop-run] | Component [cancel blocked Run and release][j-stop-run] | Shared in `execution.cancel.startup` and `execution.cancel.active` with distinct fixture barriers and release evidence. |
| `execution.isolation` — stopping one admitted operation leaves its sibling usable | Editor [concurrent Run and Debug][v-survivors] | Component [independent Run and Debug][j-stop-run], Editor [independent XDebugger sessions][j-sessions] | Shared in `execution.isolation.run-debug` and `execution.isolation.run-run`. Same-file admission remains native. |

### Runtime management

| Contract and expected observation | VS Code evidence | JetBrains evidence | Shared testing decision |
| --- | --- | --- | --- |
| `runtime.configure` — applying a configuration makes it available to the next eligible discovery or launch | Editor [setting and Reload in suite setup][v-wire] | Platform [Apply and reset][j-settings], Component [first use][j-first-use] | Shared `runtime.configure` covers first use and pending path changes. Native suites own persistence scope and settings controls. |
| `runtime.discover` — the editor shows the configured name, provider, and default | Unit [picker entries][v-picker], Editor [ordinal picker actions][v-f5] | Platform [live picker model with fake discovery][j-picker], Component [offline catalog][j-offline] | Shared `runtime.discover` opens the native picker, verifies the real catalog, and distinguishes an unresolved saved selection. |
| `runtime.select-default` — default follows the configured runtime, including Wire | Editor [F5 and empty override][v-f5] | Editor [default hosted Debug][j-hosted-debug] and [Run][j-hosted-run] | Shared `runtime.select-default` covers local and Wire defaults through Run and Debug. |
| `runtime.select-named` — an exact selector chooses that runtime under a different default | Editor [picked local and explicit overrides][v-f5] | Editor [explicit App with local default][j-hosted-run] | Shared `runtime.select-named` selects two prefix-sharing Wire entries and explicitly selects local with a Wire default. |
| `runtime.config-change` — a saved change preserves admitted work and requires Reload for new work | Editor [file transitions during suspension][v-config-change] | Editor [suspended session with service-level Apply][j-apply], Component [fingerprint during startup][j-fingerprint] | Shared path and contents cases cover a held Run and suspended Debug. Run-first and Debug-first cases independently detect same-path edits with active work and with an idle daemon. |
| `runtime.reload` — an explicit reload adopts the replacement once active work releases ownership | Editor [Reload around overlapping launches][v-survivors] | Platform [disabled Reload while busy][j-settings], Component [reread after Reload][j-offline] | Active shared transitions exercise busy Reload. Every shared transition exercises generation retirement and observes execution on the replacement application. Shared `runtime.reload` covers malformed replacement startup and explicit repair. |
| `runtime.retry` — discovery can retry on the live replacement generation | Unit [retry preserves live daemon][v-retry] | Component with fakes [retry on same daemon][j-retry] | Shared qualification gap. The pinned live daemon serves an in-memory startup catalog. A shared case needs a deterministic recoverable fault after daemon startup and before successful catalog discovery. |
| `runtime.unavailable` — an offline runtime can be listed and explicitly selecting it fails without a local result | Component [offline default for Run and Debug][v-offline] | Component [offline selection and explicit local][j-offline-run] | Shared `runtime.unavailable` covers catalog visibility, explicit and default offline selection in Run and Debug, resource release, and recovery with an available selection. |
| `runtime.reconnect` — a lost application fails its work and an explicit launch reaches a replacement | Editor [loss, Reload, new Run and Debug][v-loss] | Component [replacement and no replay][j-reconnect] | Shared `runtime.reconnect` covers abrupt application loss during Run, deliberate recovery, and replay detection. |

### Debugging and inspection

| Contract and expected observation | VS Code evidence | JetBrains evidence | Shared testing decision |
| --- | --- | --- | --- |
| `debugger.lifecycle` — launch starts an independent adapter and Stop releases it | Editor [registered adapter][v-launch] and [child close][v-survivors] | Editor [native runner and captured process][j-hosted-debug], Component [Stop while suspended][j-stop-debug] | Shared in `debugger.wire.breakpoint-inspection`, `debugger.wire.completion`, and `debugger.control`. The cases distinguish explicit Stop, normal completion, native session termination, and adapter exit. |
| `debugger.breakpoint` — an editor breakpoint binds and execution stops at the resolved location | Editor [breakpoint, tracked verification and stop][v-f5] | Editor [native breakpoint relocation][j-nav] and [stop reason][j-bp] | Shared in the original Wire case, `debugger.wire.completion`, and `debugger.control`. The local case relocates a breakpoint from a blank line. |
| `debugger.frames` — a stopped frame identifies the correct local source and position | Protocol [stackTrace after F5][v-f5] | Editor [current position and frame][j-hosted-debug], Platform [UTF-16 positions][j-position] | Shared in `debugger.frames-and-inspection` for frame order, identity, selection, and navigation. `debugger.control` exercises a same-line UTF-16 position. |
| `debugger.locals` — the selected frame exposes the expected local value | Protocol [explicit scopes and variables][v-f5], Editor [Variables pane][v-page] | Editor [Locals via XValue callbacks][j-hosted-debug] | The original case reads one numeric local. `debugger.frames-and-inspection` reads typed and shadowed locals from the selected frame. |
| `debugger.parameters` — parameters are inspectable with their bound values | Protocol [Parameters scope][v-f5] | Component [canonical parameter names][j-parameters] | Shared in `debugger.frames-and-inspection` using the displayed parameter names and launch bindings. |
| `debugger.evaluate` — evaluation uses the selected frame | Protocol [evaluate after F5][v-f5] | Editor [caller and callee evaluation][j-frame-eval] | Shared in `debugger.frames-and-inspection` with different caller and callee values, an invalid expression, and recovery in the same session. |
| `debugger.watch` — a watch refreshes its value at the next stop | Editor [rendered Watch across step][v-stale] | Editor [evaluator and load-more callback][j-watch], installed run [visible native watch][record] | Shared case `debugger.watch` exercises native registration, refresh, expansion, and removal. |
| `debugger.control` — stepping reaches the next source position and continuing finishes or reaches a new stop | Editor [workbench Step Over][v-stale], Protocol [next and continue][v-f5] | Editor [step over and resume][j-hosted-debug], Component [step through functions][j-steps] | Shared in `debugger.control` for all three step actions, Continue to a breakpoint, and Continue to completion. |
| `debugger.nested` — expanding a value exposes its actual children | Editor [Watch tree expansion][v-page] | Editor [structured value in selected frame][j-frame-eval] | Shared in `debugger.frames-and-inspection` with object members, array indices, empty collections, and a nested leaf. |
| `debugger.collection-kinds` — named and indexed children remain distinguishable | Editor [mixed provider in Variables][v-groups] | Component [mixed, unreadable, and virtual views][j-groups], Platform [independent cursors][j-tree-pages] | Shared in `debugger.collection-kinds` for named, indexed, mixed, empty, and unreadable views. |
| `debugger.lazy-pages` — collapsed values avoid eager child reads and expansion retrieves bounded pages | Editor [first two ranges on both runtimes][v-page] | Editor [two watch pages][j-watch] and [collapsed inline member][j-inline], Component [provider reads][j-reads] | `debugger.lazy-pages.wire` compares native page observations with provider reads. `debugger.lazy-pages.local` uses FQL arrays and buffered datasets. |
| `debugger.unknown-size` — an unknown count allows traversal through the final child | Editor [named continuation with 103 children][v-groups] | Platform [unknown indexed continuation][j-unknown], Component [actual Wire handles][j-groups] | Shared in `debugger.unknown-size` for exact traversal of named and indexed views with 103 children. |
| `debugger.stale-inspection` — a late page from an earlier stop cannot replace current children | Editor [held replies and rendered 777][v-stale] | Editor [old callback after step][j-watch], Platform [queued response after stop replacement][j-late] | `debugger.stale-inspection` holds a real reply across a replacement stop and observes the current tree after release. |
| `debugger.cancel-inspection` — cancellation of outstanding reads leaves a usable current session | Unit [targeted cancel forwarding][v-cancel-page] | Component [held and queued pages cancelled with zero reads][j-cancel-page] | Vim requires the shared native cancellation case. The desktop profiles retain their approved gap and native evidence. |
| `debugger.suspended-host-loss` — losing the application terminates suspended Debug with an error | Editor [passive loss with active siblings][v-loss] | Component [loss while suspended][j-loss] | Shared in `debugger.suspended-host-loss` for passive failure, OS adapter exit, explicit Reload, a replacement launch, and no replay. |

The Vim driver exercises the debugger contracts above through production Vim
commands, rendered rows, source positions and editor-owned signs. Shared
`debugger.live-breakpoints` replaces breakpoints while suspended and
`debugger.exception` checks the terminal runtime error. The installed archive
exercises independent debugger sessions against one Wire host.
[Vim driver](../../extensions/vim/test/debug_driver.vim) · [Native and installed debugger checks](../../extensions/vim/test/debug_native.vim) · [Architecture and parity](vim-debugger.md)

### Differences that affect interpretation

**Admission and saving.** VS Code's execution manager rejects a second Run for the same document. A JetBrains client test starts two Runs of one source with independent runtime directories. The latter bypasses the native runner's admission decision. Verify both user-facing entry points before proposing a common same-file policy. Likewise VS Code offers Save and Run for a dirty file while the JetBrains runner saves the edited document. The common requirement is which source version executes after the editor accepts the launch. [VS Code admission and save][v-duplicate] · [JetBrains concurrent directories][j-concurrent-directory] · [JetBrains native save][j-save]

**Presentation.** VS Code's leaf ranges and JetBrains' load-more callbacks expose the same ordered children with different gestures. A VS Code window's saved picker selection and a JetBrains Run configuration's saved selector also have different lifetimes. Share the selected runtime's effect on a launch. Keep gestures, placement, persistence scope, and focus in native tests. [VS Code runtime guide][v-runtime-guide] · [JetBrains runtime guide][j-runtime-guide] · [Packaged paging observations][record]

**Coverage gaps.** Descriptor construction, a catalog filled by a fake RPC, an acknowledged DAP request, a visible scalar, and a reaped process answer different questions. No contradictory Ferret result on equivalent editor inputs was established by this audit. The language milestone below supplies native JetBrains LSP evidence. Cancellation of an outstanding inspection page remains a separate debugger qualification task.

## Proposed testing layers

| Layer | Responsibility | Disposition of current tests |
| --- | --- | --- |
| Editor-specific unit | Encoding, validation, state transitions, cancellation IDs, generation races, platform mappings. | Retain the grammar, configuration, coordinator, formatter, and adapter tests. Controlled responses make rare branches reproducible. |
| Editor-specific integration | Native registrations, workbench interactions, UI thread/disposal rules, process and transport regression tests. | Retain real-daemon component tests, direct DAP tests, Quick Pick and Swing behavior, and native race/fault tests. Supplement gaps at the registered editor entry point. |
| Shared conformance | The same user-observable Ferret operation, fixture, expected values, and assertions on each eligible editor. | Start with a new shared case. Move a duplicated assertion only after the shared case reaches the same boundary and reproduces its regression. Preserve unique native assertions. |
| Packaged-editor acceptance | Install the actual distribution into a fresh profile, activate it, use its bundled daemon, and exercise a representative native flow. | Retain installed VSIX diagnostics and the packaged GoLand smoke. Reuse the first shared case here when an installed harness can supply its driver out of band. Record the artifact digest. |

A driver may invoke a registered editor command, request completion from the editor, expand a real tree node, or call a native debugger model as the IDE would. It may passively observe adapter messages to correlate a stop, inject a fixture fault, or record a process exit. A conformance action cannot issue an LSP request to a server, a `DebugSession.customRequest('variables')`, an inline adapter message, or a gRPC Run in place of the editor operation. The same distinction applies on JetBrains to `RealDapLaunch` and direct execution clients. Some JetBrains frame tests start XDebugger with a test-created process starter, then use genuine native frame callbacks. They establish the latter behavior. Registered launch needs its own evidence. [Inline DAP client][v-inline] · [Standalone transport smoke][v-daemon-smoke] · [JetBrains DAP harness][j-real-dap] · [Frame fixture launcher][j-frame-launch]

## Common runner and native drivers

The runner and shared scenarios live in `tools/editorium/internal/conformance` in the existing Go module. Its opt-in test entry point uses the central integration catalog to launch a Mocha extension host or a dedicated Gradle platform test. The Wire fixture module owns the application and the post-Stop client probe.

| Approach | Benefit | Cost and decision |
| --- | --- | --- |
| Shared Go scenarios driving native test hosts | One owner for expected behavior, fixture barriers, concurrency, deadlines, cleanup, and results. Each driver performs small native operations and reports what happened. | A small control channel and two harness entry points are needed. The debugger, language, and execution cases use this approach. |
| Declarative scenarios interpreted in Mocha and JUnit | A shared file of inputs and expected outputs is sufficient for simple, independent queries. Each editor can run entirely in its familiar framework. | A pending page, step, release barrier, and sibling Run would require two implementations of event matching, cancellation and branching. Keep fixtures declarative and write scenario control flow once in Go. |

**Implemented transport.** The native harness connects to an ephemeral Go loopback listener. Its first JSON line authenticates a random per-attempt token and declares the editor/build, protocol version, and supported operations. Only a compatible driver can run the case. Subsequent newline-delimited JSON messages carry a request ID and result or error, or an independent event with a session handle. The token is excluded from the bridge trace.

The original debugger case uses `open`, `configure`, `discover`, `select`, `breakpoint`, `launch`, `locals`, `stop`, and `shutdown`. The native debug observations are `stopped`, `terminated`, and `adapterExit`. Positions use the canonical source path and zero-based editor line and column when available. Frame handles belong to a specific stop generation. Drivers read native values and preserve their display text and available type. For the breakpoint case, Go requires a numeric type and parses the display value.

The runner takes an event cursor before launch and Stop. Each stream retains up to 512 observations for matching, so a notification may precede its action response. Request and event waits have deadlines. A cancelled in-flight request closes the bridge, and each driver tears down its owned session on disconnect. Cleanup has an independent deadline. On Unix the JetBrains attempt supplies a private Gradle daemon registry. The pinned Gradle wrapper writes a daemon PID log there before its single-use daemon detaches. The runner waits for both the wrapper group and the registered group, including workers that outlive the daemon. It records forced cleanup as a failure and checks for surviving groups. On Windows the runner owns a kill-on-close job and keeps it open while descendants finish within the same cleanup deadline, even after the wrapper exits. If owned processes remain at the deadline, it records forced cleanup as a failure, terminates the job, and waits up to five additional seconds to verify termination before closing the handle.

### Driver boundaries

The table describes which layer owns each editor gesture.

| Domain | Smallest useful operations and observations |
| --- | --- |
| Workspace and document | Open/close the isolated workspace and open a saved fixture. Return a document handle, editor-reported identity, and language where exposed. The runner starts and shuts down the native harness. |
| Runtime | Apply a runtime configuration, open or refresh discovery, observe catalog entries, and select one by exact identity for this launch. Return the name, provider, default and selection as the editor exposes them. |
| Debug and inspection | Set a source breakpoint, start Debug, observe binding, suspension, selected frame/source, and terminal state. Read Locals through that frame and stop the specific session. Return handles and observed values. Keep child-exit and Wire-release evidence independently sourced. |
| Events and evidence | Establish an event cursor, await observations after it, cancel a pending operation, and collect logs, relevant native output/model snapshots, and process evidence on failure. |
| Language | Open and edit native documents, observe language-server state and editor features, and exercise recovery. |
| Run | Start from a document handle and revision with the runtime, JSON bindings, and working directory. Observe admission, native output, diagnostics, and the terminal outcome using a Run ID. Stop that specific Run. |
| Expanded debugger | List and select frames, read native scopes, evaluate in the selected frame, manage watches, expand values, navigate ranges or continuations, step and continue. The stale inspection case can hold and release a reply while the debugger remains responsive. |

**Data.** Identify a saved document by workspace root and relative path segments, with its original URI retained for evidence. Convert editor positions at the boundary to zero-based lines and UTF-16 columns and use end-exclusive ranges. Preserve URI scheme and root identity. Never match by basename, fold case indiscriminately, or normalize runtime-host directory strings using the editor host's path rules. An unavailable location, count, or type stays absent. Keep original diagnostic text, severity, code, range, and document revision when available. Preserve a variable's name, display text, optional type, expandability, and any supplied named/indexed counts. Distinguish a continuation from a child and an unknown count from zero. Use opaque handles for runs, debug sessions, frames, and nodes. Retain raw output with its stream and order, explicit terminal outcome and optional exit code, and distinguish absent content from JSON null. Assertions can parse declared JSON. Drivers never evaluate FQL, invent counts, or manufacture an expected result.

**Time and ownership.** Register listeners and take a cursor before issuing an action, including launch and Stop. Give each launch an operation ID before dispatch and associate it with the native session ID or process handler as soon as the editor supplies one. Buffer an early stop until that association is known. Reused display names cannot distinguish concurrent sessions. Use independent request IDs for overlapping operations. Keep a bounded per-driver event history with monotonically increasing delivery sequence and per-session stop generation. Signal overflow as loss of evidence. Correlate editor and fixture streams by launch, source and connection identity, without assuming a shared clock. Serialize only operations the native editor itself requires to run on its UI thread. On JetBrains, schedule UI work on the EDT and complete callbacks asynchronously. On VS Code, keep the extension host event loop available while the workbench acts.

Frame and variable handles expire on resume, a replacement stop, or session end. Reject stale handles before using another stop's values. Retain any late response in the trace and inspect what the editor actually displayed after delivery. A driver discarding a callback cannot prove that the product discarded it. Give each operation and case a deadline. Propagate cancellation to the native operation when exposed and record the observed result. Cancelling a runner wait, cancelling a product request, stopping a debug session, and reaping its process are four distinct observations. Await the effect independently of the action acknowledgement.

## Fixtures and process ownership

| Resource | Owner, isolation, and reuse |
| --- | --- |
| FQL and workspaces | The runner copies each case’s declared input files into a fresh workspace for each editor. VS Code already has [language and execution fixtures][v-fixtures] and a two-root workspace. JetBrains real-process suites generally write programs inline. Consolidate only programs whose contents, inputs and observations are shared. Leave grammar, multi-root settings, and IDE project setup with their owners. |
| Runtime configuration | The Wire debugger case writes JSON into the isolated workspace using the ready endpoint and a deterministic runtime name. Keep the application filesystem in a separate temporary root and separate it from any working-directory override. Tests that compare roots should put distinct marker values in each. Save through editor settings and wait for catalog observation before launch. |
| Independent Wire application | Build the non-distributed [Wire fixture][host] once per compatible toolchain/host. Start a fresh process for each Wire debugger attempt on its self-selected loopback port, keep stdin open, and read JSON events and stderr continuously. Only the fixture owner shuts it down or injects deliberate host loss. Existing [TypeScript][v-host] and [Kotlin][j-host] wrappers remain useful to their native suites. The Go runner owns the fixture for shared debugger cases. |
| Instrumentation and fault injection | Use `DEMO::IDENTITY` to prove remote execution. Later cases can hold compilation, connection, close, a variables read, or a tokenized `DEMO::BLOCK`. Await `armed` before triggering the operation and `held` before releasing or cancelling it. Match `compile`, `debugSession`, `connectionClosed`, and `released` to a specific connection. `DEMO::INSPECTED` can expose known, unknown, mixed, and unreadable children. Its read counter is host-wide. Compare deltas only across an isolated interval or use separate hosts. [Events][host-events] · [Barriers][host-barriers] · [Child provider][host-rows] |
| Editor and daemon | The runner owns the disposable editor harness/profile and its workspace. The production integration and editor own LSP, the project/window execution daemon, and each DAP launch. Observe child identity while it is alive and wait for that child's exit. Ending Debug may legitimately leave the execution daemon serving the project. On final workspace/host shutdown, check remaining owned descendants. |
| Versions and packages | Acquire the host daemon through the existing [single pin][pin] and cache verification. Reuse the [fixture module][host-module] and JetBrains' linked-module identity check. Keep driver code out of the VS Code production entry point and JetBrains main sources/resources. Validate actual VSIX entries, bundle inputs, and ZIP/JAR contents for absence of test code and fixtures when the drivers first ship alongside production builds. [VSIX validator][v-package] · [JetBrains build][j-gradle] |

On failure, capture the event histories, model or screenshot, child status, and bounded logs first. Release held barriers, request editor-owned Stop and workspace closure, wait for each owned process, then close fixture stdin and await exit. Use a separate cleanup deadline and terminate only positively identified remaining descendants. Surface cleanup failures alongside the original assertion. A forced cleanup after a timeout cannot satisfy a graceful-release assertion. Each rerun uses new directories, a new endpoint, and a fresh profile or fully reset project. Preserve failing evidence outside disposable directories and redact credentials. Avoid fixed ports, platform shell signals as the only teardown mechanism, and sleeps as readiness checks.

## First milestone

**Case `debugger.wire.breakpoint-inspection`.** Run one Go case with identical assertions and fixture bytes for both integrations. Configure `local` as the default and `App` as the only named Wire entry. A mistaken local fallback cannot execute the fixture's function.

```fql
LET answer = DEMO::IDENTITY(41.5)
RETURN answer
```

| Step | Acceptance evidence |
| --- | --- |
| 1. Start and configure | The runner starts a controlled fixture in its own root and receives `ready`. Apply the generated configuration through the editor. Observe a real catalog showing `App` with provider `wire` and `local` as default. Select the exact `App` entry for the launch. |
| 2. Open and launch | Open the saved document, install a breakpoint on line two, arm observers, and launch from the production editor entry point using that selection. Record the adapter child's identity. Observe the fixture's compile of this source and debug-session creation on the same connection. |
| 3. Confirm the stop | Observe successful binding and a breakpoint stop for this session at the fixture's return line. Establish the selected frame and source in the editor. A returned launch handle, a requested breakpoint, or a pause on entry is insufficient. |
| 4. Read the local | Read the immediate Locals row named `answer` in the selected frame. Require a numeric type and a display value that parses to `41.5`. Scope and row observations must belong to that stop. The scenario owns the expected value. |
| 5. Stop and verify release | Stop the suspended session through the editor. Require editor session termination, exit of that specific adapter, and one `connectionClosed` and one `released` for the launch connection. Accept independent arrival orders. Keep the external application alive throughout. |
| 6. Prove survival and finish | From the fixture side, complete a fresh Wire handshake against the same process/endpoint and close that new binding. Give it its own connection ID. A PID or open TCP port is insufficient. Finally tear down the workspace, editor and fixture, and emit the same case ID, outcome, and supporting evidence for each editor. |

The sequence below shows the shared breakpoint case at the ownership boundaries. The three Stop observations are independent and may arrive in any order.

```mermaid
sequenceDiagram
    participant G as Go scenario
    participant N as Native driver / editor
    participant D as ferretd (DAP child)
    participant W as Wire fixture
    G->>W: Start isolated application
    W-->>G: ready
    N->>G: Authenticate bridge and declare operations
    G->>N: Apply config, discover and select App
    N-->>G: Native catalog and selection
    G->>N: Open fixture, set breakpoint, launch
    N->>D: Native Debug launch
    D->>W: Compile and create debug session
    W-->>G: Correlated compile and debugSession events
    D-->>N: Verified breakpoint and stopped event
    N-->>G: Selected frame and stop
    G->>N: Read native Locals
    N-->>G: answer, numeric type, 41.5
    Note over G: Assert value and stop identity
    G->>N: Stop this session
    N->>D: Native Stop
    D->>W: Close launch binding
    par Editor termination
        N-->>G: Session terminated
    and Process exit
        N-->>G: Observed DAP child exited
    and Wire release
        W-->>G: connectionClosed and released
    end
    G->>W: Fresh client handshake and query
    W-->>G: Result 73 and distinct binding released
    G->>N: Shut down editor and workspace
    G->>W: Close stdin and await exit
    Note over G: Record outcome and cleanup evidence
```

**VS Code.** The isolated 1.95.0 workbench renders the registered Ferret Quick Pick. Playwright reads the primary label and provider detail, clicks the exact named row, then reopens the picker and reads its active item. Current-file Debug consumes that saved choice. A passive tracker pins the first stop and correlates the selected frame with the stack trace received after that stop. Resume, session termination, or a replacement stop invalidates the observation. The disposable workspace enables `debug.showVariableTypes`. The driver expands Locals and reads the rendered name, type, and display value of its immediate children. The extension host observes its actual child process closing independently of VS Code’s session termination event. The renderer selectors depend on the pinned workbench. [VS Code driver](../../extensions/vscode/src/conformance)

**JetBrains.** A dedicated test sandbox stages the verified current-host executable and version marker beside the plugin libraries. The heavy platform fixture opens the runner’s workspace, applies the project configurable, chooses the named entry in the live Swing picker model, and launches the resulting configuration through the registered Debug executor. XDebugger supplies the verified breakpoint presentation, stop reason, source and selected frame. XValue tree callbacks supply the Locals. Headless selection exercises the production picker model. Native popup placement remains covered separately. [JetBrains driver](../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/conformance)

While suspended, the JetBrains driver finds the unique child of its test JVM whose executable matches the installed daemon and whose arguments are `dap --runtime-config <this attempt’s file>`. After native Stop it requires both session termination and completion of the same OS handle’s `onExit()`. The driver reads Unix arguments from the JDK. On Windows it pairs the direct child PID with the IntelliJ process list and decodes the OS command line with `CommandLineToArgv`. Missing or ambiguous identity fails the operation. Native Linux and Windows qualification is pending.

**Wire survival.** The runner matches compilation of the fixture and debug-session creation to a connection ID. It requires one successful close and one stream release for that binding after Stop. A separate fixture client then performs a fresh handshake and runs `RETURN DEMO::IDENTITY(73)`. Go checks the actual numeric output and the distinct binding’s successful operation and release. Closing fixture stdin ends its engine after the editor finishes. [Fixture instrumentation](../../fixtures/wire-host/events.go) · [Fresh client](../../fixtures/wire-host/probe.go)

**Task 1 teardown investigation.** The baseline Gradle daemon trace records `ProvenanceEvents.doStoreEntry` trying to obtain `ProvenanceStorage` after `HeavyPlatformTestCase.tearDown` disposed the project. Its JUnit result passed. A subsequent baseline run logged a held line-status tracker for the opened FQL file. The conformance fixture closes the file, run content, breakpoint and settings editor before project disposal, and retains worker stderr, JUnit output and IDE logs to expose late failures. No production lifecycle change was required.

**Development-host validation, November 30, 2026.** On macOS arm64, one scoped run and two unscoped runs passed per editor using `ferretd 1.0.0-alpha.15`. VS Code 1.95.0 and IntelliJ IDEA IU-262.8665.337 each reported `answer = 41.5` at the return-line breakpoint. Every attempt recorded session termination, exit of the observed adapter, release of both Wire bindings, the fresh query result `73`, and successful cleanup. A temporary Go overlay changed the expected local to `42` for a separate VS Code run. It failed in the Locals phase, preserved the actual value and closed all test-owned resources. The six passing attempts used development hosts. Packaged-editor execution and native Linux/Windows qualification are later milestones.

After the lifecycle fixes, three more unscoped runs passed on macOS arm64, including a fresh run after forced JetBrains cleanup. Both drivers reported `Float` and `41.5` from Locals. A wrong-value VS Code run preserved both in its failure and closed all four resources. A separate JetBrains run held at that breakpoint, suspended its test worker, and interrupted the Go runner. The result recorded the shutdown timeout and forced cleanup. An OS process check confirmed that the wrapper, detached Gradle daemon, worker, both `ferretd` children, and Wire host had all exited. An earlier scoped VS Code attempt exceeded its harness exit deadline after the assertions passed. Its scoped rerun exited cleanly.

## Shared debugger qualification

The original Wire breakpoint and Locals case remains the execution-isolation
helper. `debugger.wire.completion` adds a separate Continue and relaunch sequence
with its own process and Wire evidence. Frames, Locals, parameters, evaluation,
and nested values share one local session. Watch refresh, late inspection, and
application loss run in isolated attempts. The two paging cases separate
instrumented Wire reads from local array and dataset behavior. See the
debugging inventory for the contract mapping.

The [FQL fixtures](../../fixtures/conformance/debugger) include a nested call
stack, a Unicode stepping program, a changing structured watch, four provider
collection shapes plus an empty collection, two unknown-size views, a
million-row provider, local array and dataset pages, and a source that replaces
the inspected value after a step. Recovery pairs the original
`breakpoint-inspection.fql` with `recovered.fql`.

| Evidence | Source |
| --- | --- |
| Session, frames, and positions | Each editor reports the selected frame and the active document and caret after navigation. The runner checks the source file and line when selecting the caller and returning to the callee. Lines and available columns use zero-based UTF-16 positions. |
| Values and watches | VS Code reads direct children by their full path in Variables and Watch. Small expansions require a rendered value for every child. For virtualized pages, the driver observes visible children and uses the corresponding workbench DAP response for offscreen values. JetBrains uses XValue callbacks and the session's Watch and Variables trees. |
| Inspection timing | The driver holds a real Variables reply at stop A. At stop B, Go checks an independently expanded Watch before release. A bounded native tree observer records the Variables parent and its direct children across delivery. The runner checks those observations before issuing another evaluation or expansion. |
| Wire reads and release | The isolated host supplies counter snapshots and indexed page requests. Go checks the absolute range and read cost of each gesture, continuity between gestures, the counter after the editor releases its binding, and every page in the drained fixture history. |
| Completion and loss | Go classifies the outcome using the editor's Stop action, the observed shutdown request, diagnostics, target exit status and the specific adapter child's OS exit. Host recovery uses fresh application and debugger identities and a different source to expose replay. |

VS Code 1.95 variable-request tokens are cleared on the workbench's continued
event. The pinned adapter serializes inspection and step requests, so a step
queued behind a provider-held inspection does not establish a VS Code cancel.
JetBrains can invalidate pending inspection when dispatching control, and its
lower-level real-process test demonstrates cancellation with zero reads and a
usable session. An equivalent shared native cancellation gesture remains
unqualified. The stale-reply case gates a completed reply and covers isolation
after delivery. [VS Code debug session](https://github.com/microsoft/vscode/blob/1.95.0/src/vs/workbench/contrib/debug/browser/debugSession.ts) · [JetBrains cancellation test][j-cancel-page] · [VS Code cancel forwarding][v-cancel-page]

### Development-host validation, December 2, 2026

The complete debugger selection passed all 11 cases in each editor on macOS
26.7.3 arm64. The final unscoped run passed all 22 attempts with clean
teardown. The harnesses used VS Code 1.95.0, IntelliJ IDEA Ultimate
IU-262.8665.337, and the checksum-verified `ferretd` 1.0.0-alpha.15. Editorium
used Go 1.26.0 and the Wire host used Go 1.26.1. VS Code used Node.js
26.13.1. The JetBrains worker used Temurin 25.0.4.1. Local loopback sockets
required running outside the command sandbox. VS Code used the pinned Electron
binary with `--disable-gpu` through the existing local test executable override.
The development checkout was based on `0e6daa3`.

| Evidence | Result |
| --- | --- |
| Frames, bindings and control | Both editors selected `inner`, its caller `outer`, and the corresponding source locations. Selected-frame inspection distinguished the shadowed values `23` and `12`, bound parameters kept their `@` prefixes, and the runtime displayed null as `None` with value `NONE`. The control case reached column 16 on the line containing an emoji, then stepped into and out of `add`. |
| Native watch | Both editors retained one watch across stops, rendered `Array(1)` then `Array(2)`, expanded the refreshed members with values `22` and `33`, and removed the watch from the model. |
| Million-child page | Both Wire providers reported zero reads while collapsed, then 100 reads for each 100-row page at offsets 0 and 100. VS Code directly opened rows 999900–999999 with 100 further reads. JetBrains exposes sequential load-more. Both local array and local dataset cases returned two bounded native pages. |
| Late reply | Both runs held 100 old rows at generation 1, observed generation 2, released the same DAP sequence, evaluated the current value, and read only `0 = 777` from the current Variables tree. |
| Host loss | Both reported the lost Wire connection, failed with exit code 1, and independently observed the original adapter exit. A fresh launch on the replacement application reached its breakpoint, read `73`, and completed with exit code 0. Drained host histories matched the expected launches and B’s binding closed once. |
| Repetitions | Watch refresh, million-child Wire paging, stale-reply isolation, and suspended host loss each passed three consecutive attempts per editor, including the complete domain run. Three further stale-reply attempts per editor recorded the held first child as `0 = Array(1)` and the current first child as `0 = 777`. |
| Regression suites | Each editor passed both execution cancellation cases, both execution isolation cases, five runtime transitions, and runtime reconnect. The VS Code native suite passed 225 unit tests, the daemon transport smoke, and 49 integration tests. JetBrains passed 248 unit and platform tests and 51 real-process tests. The Windows-only command-line decoding test was skipped on macOS. |
| Lint and archives | Both linters and package checks passed. The darwin-arm64 VSIX contained one verified daemon and the universal JetBrains ZIP contained six. Archive inspection checked the VS Code production bundle and JetBrains JAR entries for conformance code. Plugin Verifier reported compatibility with all four configured IDE builds. |
| Negative validation | A Go overlay expected `42` for the real VS Code Locals row `answer`. The native harness reported `41.5` and the case failed with clean teardown. Focused Go tests rejected stale frame and generation identities, wrong or duplicated rows, excessive provider reads, obsolete rows in the current tree, missing releases and adapter exits, and events from another session. |
| Cancellation gap | Separate Go overlays held the Wire Variables call and invoked native Step Over concurrently. VS Code recorded zero child reads and no interruption before fixture release. The step and fresh inspection completed after release. JetBrains interrupted the held call before fixture release with zero reads, then reached a new stop and evaluated `777` in the same session. The shared case remains open. The native and component regressions remain in place. |

The representative frame, watch, paging, stale-reply and loss attempt
directories under `.dist/conformance` are `vscode-2917813182`,
`vscode-2450497744`, `vscode-3727362204`, `vscode-707024953`,
`vscode-3731637361`, `jetbrains-2353269539`, `jetbrains-3994188196`,
`jetbrains-2705124100`, `jetbrains-1447110515`, and
`jetbrains-3043720941`. The deliberate wrong value is in
`vscode-1899480490`. The cancellation probes are in `vscode-2881386474`
and `jetbrains-1116142378`. Command output, overlay inputs, and the archive
hashes are in `.dist/debugger-validation`.

```sh
export GOTOOLCHAIN=go1.26.0+auto
make test SUITE=conformance CASE=debugger
go -C tools/editorium test -count=1 ./...
go -C tools/editorium test -race -count=1 ./internal/conformance -run '^TestDebugger'
go -C tools/editorium vet ./...
go -C fixtures/wire-host test ./...
for editor in vscode jetbrains; do
  make test "$editor" SUITE=conformance CASE=debugger
  for repeat in 2 3; do
    for case_id in debugger.watch debugger.lazy-pages.wire debugger.stale-inspection debugger.suspended-host-loss; do
      make test "$editor" SUITE=conformance CASE="$case_id"
    done
  done
  for case_id in execution.cancel execution.isolation runtime.config-change runtime.reconnect; do
    make test "$editor" SUITE=conformance CASE="$case_id"
  done
  for repeat in 1 2 3; do
    make test "$editor" SUITE=conformance CASE=debugger.stale-inspection
  done
done
make test vscode SUITE=conformance CASE=debugger.frames-and-inspection
GOFLAGS="-overlay=$PWD/.dist/debugger-validation/wrong-inspection-overlay.json" make test vscode SUITE=conformance CASE=debugger.wire.completion
GOFLAGS="-overlay=$PWD/.dist/debugger-validation/cancel-probe-overlay.json" make test vscode SUITE=conformance CASE=debugger.stale-inspection
GOFLAGS="-overlay=$PWD/.dist/debugger-validation/jetbrains-cancel-probe-overlay.json" make test jetbrains SUITE=conformance CASE=debugger.stale-inspection
make test vscode
FERRET_TEST_PASSIVE_HOST_LOSS=1 make test jetbrains
make lint vscode
make lint jetbrains
make package vscode TARGET=darwin-arm64
make package-check vscode TARGET=darwin-arm64
make package jetbrains
make package-check jetbrains
python3 .dist/debugger-validation/inspect-packages.py
git diff --check
```

Shared debugger qualification on Linux, Windows, and installed editor profiles
remains open. The earlier installed-editor inspections retain their historical
scope and artifact identities.

### Review follow-up, December 2, 2026

On the same macOS arm64 host, the stricter checks passed all 22 debugger
attempts. Both editors selected the caller and callee in the source editor and
distinguished the two Watch leaves, `rows[0].value = 22` and
`rows[1].value = 33`. A Go overlay changed the second expectation to `22`.
VS Code reported the full path and the rendered value `33`, failed the case,
and closed every resource in its cleanup report.

Both editors traversed all 103 children in each unknown-size view. Each
selected view had an absent count and delivered at least two pages containing
values. The million-row Wire fixture recorded zero collapsed reads, 100 reads
per requested page, and final totals of 200 on JetBrains and 300 on VS Code
after native Stop and binding release. VS Code's third page began at 999900.
The drained host histories contained only the requested pages.

With the old 100-row Variables reply still held, both editors showed
`0 = 777` in the new stop's Watch. On release, VS Code finished painting
children of the old `Rows` parent before the Variables pane switched to
`Array(1)`. Every sampled child under the replacement parent was `0 = 777`.
JetBrains had already expanded the replacement in Variables before delivery
and retained it afterward. The runner also rejects a temporary overwrite or
append under the replacement parent and a return to the old parent.

Explicit Stop produced target status 130 on JetBrains. VS Code supplied a
native shutdown request without a target status. In both cases the observed
adapter exited cleanly with status 0. Passive host loss produced a Wire
diagnostic, target status 1 and adapter status 1 in both editors. Both
replacement sessions completed with target and adapter status 0.

The complete run is in `.dist/debugger-validation/fix-all-debugger.log`.
Representative stale-reply traces are in `vscode-2101920687` and
`jetbrains-1580228610` under `.dist/conformance`. The deliberate Watch
failure is in `vscode-918599424`.

Watch, Wire paging, stale delivery and suspended host loss each passed three
times per editor with clean teardown. The VS Code suite passed 226 unit tests,
the daemon transport smoke, and 49 integration tests. The JetBrains suite
passed 248 unit and platform tests and 51 real-process tests. The VS Code
drive-letter test and JetBrains Windows command-line test were skipped on
macOS. Both linters passed, including Plugin Verifier on four IDE builds.
The Go tooling suite, focused debugger race tests and vet passed. Package
checks verified the darwin-arm64 VSIX and the universal JetBrains ZIP.
Archive inspection found one and six daemon payloads respectively and no
conformance code in the VS Code production bundle or the packaged JARs. Native
Windows navigation and shared outstanding-inspection cancellation remain open.

The follow-up used the same toolchains and test executable override as the
earlier run. The focused repetitions and negative run used these commands.

```sh
make test SUITE=conformance CASE=debugger
for editor in vscode jetbrains; do
  for repeat in 1 2; do
    for case_id in debugger.watch debugger.lazy-pages.wire debugger.stale-inspection debugger.suspended-host-loss; do
      make test "$editor" SUITE=conformance CASE="$case_id"
    done
  done
done
GOFLAGS="-overlay=$PWD/.dist/debugger-validation/fix-watch-negative-overlay.json" make test vscode SUITE=conformance CASE=debugger.watch
make test vscode SUITE=conformance CASE=debugger
make test SUITE=conformance CASE=debugger.suspended-host-loss
```

## Language milestone

The Go catalog selects fixtures and mandatory driver operations per case. Language attempts acquire the pinned daemon through the existing editor adapter. The Wire application, runtime configuration and debug settings belong to debugger attempts. Drivers open real file-backed documents, report native classification and contents, and return an opening handle and revision. Requests using expired handles or revisions fail. Positions are zero-based UTF-16 with end-exclusive ranges. [Shared assertions](../../tools/editorium/internal/conformance/language_scenarios.go)

| Driver operations | Observed state |
| --- | --- |
| `document.open`, `document.create`, `document.read`, `document.edit`, `document.save`, `document.close` | Native file identity, language, buffer text, dirty flag, opening handle and revision. The runner reads the file independently to check save and isolation. |
| `diagnostics`, `completion`, `completion.accept`, `hover`, `definition`, `highlighting`, `format` | Completed analysis with visible diagnostics, lookup labels and accepted text, documentation, a navigation target, token categories or the actual formatted buffer. Read-only results must match the requested opening and revision. |
| `server.status`, `server.restart`, `server.disrupt`, `shutdown` | Identity and exit of the owned process, native failure state and normal host teardown. The same dirty document must regain diagnostics and hover after recovery. |

**Fixtures.** `query.fql` contains a local, a function declaration and a call, based on the existing VS Code LSP capabilities fixture. Its nested namesake supplies a second URI. `invalid.fql` starts with a known syntax error, `control.txt` checks classification, and `highlighting.fql` contains the five token categories. The runner edits buffers in memory for completion, replacement diagnostics and restart continuity. `unformatted.fql` and the two independently maintained goldens exercise formatting. Only input files enter the test workspace. The goldens preserve the pinned formatter’s final blank line. [Language fixtures](../../fixtures/conformance/language)

**Observation.** VS Code uses language providers, the actual suggestion widget, Problems diagnostics, the semantic-token legend, the format command, and the extension’s restart command. JetBrains opens files in a project content root and uses its native lookup, Quick Documentation, Go to Declaration, highlighting passes, Reformat Code and project LSP manager. A qualified lookup can display `math::abs` while inserting only `abs` after the existing namespace. Shared assertions use the displayed candidate. The original native tests continue to cover editor-specific presentation, TextMate scopes, installed activation, format-on-save, restart serialization and binary resolution. The native hover, definition and invalid-document assertions overlap the new development-host cases and are candidates for later consolidation.

**Synchronization.** VS Code passively observes versioned publications from the owned child and waits for matching visible diagnostics. JetBrains pairs its native notification and the client’s versioned traffic log with the warning and error markers installed in the document markup. The language fixture registers the IDE’s highlighting passes before opening the first document. Diagnostics reads observe the native refresh and check severity, message, UTF-16 span and multiplicity. Both retain early observations and bound the wait. Empty analysis, expired input, and deadline failures are distinct. Incremental gestures edit the live buffer. The pinned daemon advertises full-document transport synchronization. The lifecycle case observes the identified server process before disruption, the editor’s failure notification or state, recovery of the unsaved symbol, and independent process exit during normal host teardown. [VS Code driver](../../extensions/vscode/src/conformance/language-driver.ts) · [JetBrains driver](../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/conformance/NativeLanguageDriver.kt)

### December 1, 2026 qualification

The development hosts ran on macOS 26.7.3 (arm64) with VS Code 1.95.0, IntelliJ IDEA Ultimate build IU-262.8665.337 and the repository pin `ferretd 1.0.0-alpha.15`. Each unscoped run exercised the same seven cases per editor, including native completion acceptance, same-document navigation and language-server disruption and recovery. Each lifecycle result recorded the server’s exit during workspace disposal. Linux and Windows development hosts and installed-editor language runs await qualification.

| Check | Observed result |
| --- | --- |
| Repeated language conformance | Three consecutive unscoped runs of the final code passed all seven cases on each editor (21/21 per editor, 42/42 total). All 42 result files reported successful cleanup. Each editor-scoped Make invocation also passed all seven cases. |
| Task 2 regression | The shared Wire breakpoint-inspection case passed in both editors before implementation and again with the language runner. Each attempt retained its native observations and independent process and Wire-release evidence. |
| Runner and driver contract | Go tooling tests and vet passed. Controlled checks rejected a wrong diagnostic span, missing or obsolete diagnostics, missing completion, incorrect formatting, a stale revision and an operation deadline. The deadline check passed 40 consecutive repetitions. The Make interface rejected an unknown language case. [Negative cases](../../tools/editorium/internal/conformance/language_test.go) |
| Native JetBrains tests | 244 unit/platform tests passed. One Windows argument-decoding test was skipped on macOS. All 51 real-process tests passed with passive host-loss testing enabled. |
| Native VS Code tests | The final full run passed all 219 unit tests, the daemon smoke and all 45 integrations, including all three native LSP tests. An earlier run passed 44 of 45. The million-item dataset Variables test on local observed two page requests where it expected one. A clean checkout of Task 2 at `0c47020` reproduced the same assertion on the App runtime. |
| Packages | Both integration linters and package checks passed. The darwin-arm64 VSIX’s shipped JavaScript matched a production bundle with 320 inputs and no test driver. Inspection of the universal JetBrains ZIP and its 26 JARs found six daemon payloads and no conformance classes or fixtures. |

**Path canonicalization follow-up.** VS Code language snapshots and definition targets now resolve filesystem paths while retaining the original document URI. Six native driver regression tests cover document lifecycle, directory aliases (junctions on Windows), both definition result formats, absent definitions and unresolved targets. Four checks failed before the fix on macOS; all six passed after it. On macOS arm64, `make lint vscode` and `make test vscode` passed (225 unit tests, daemon smoke and 45 integration tests). The full test run used Go 1.26.1 and Node.js 26.13.1. `make test vscode SUITE=conformance CASE=language` passed all seven cases with successful cleanup, including the lifecycle case's language-server exit. The tests include Windows drive-letter assertions and run in the existing native test matrix; native Windows and Linux qualification of this fix remains outstanding. Packages were not requalified for this follow-up. [Path regression tests](../../extensions/vscode/src/test/conformance-language-driver.test.ts)

Signature help and document symbols retain their existing VS Code native coverage. The equivalent JetBrains observations remain open. The five-category highlighting case qualifies semantic classification. Native TextMate fallback and editor-specific color rendering have separate evidence requirements.

## Shared execution scenarios

The Go catalog registers eleven cases covering the nine execution contracts. [Shared scenarios](../../tools/editorium/internal/conformance/execution_scenarios.go) · [FQL fixtures](../../fixtures/conformance/execution)

- VS Code invokes the registered Run and Cancel commands and reads the Ferret Execution output model. The dirty-document case acts on **Save and Run** in the workbench. The observer scopes preparation, running, and terminal output to the workspace-relative document and its current launch. [VS Code driver](../../extensions/vscode/src/conformance/execution-driver.ts)
- JetBrains sets the production Run configuration fields, invokes the registered executor, reads its attached Run console, and associates the Run ID with the native process handler. Stop acts on that handler. The IDE runner saves the dirty document. [JetBrains driver](../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/conformance/NativeExecutionDriver.kt)
- The execution fixture set provides saved and edited queries, local and hosted binding round trips, nested-source filesystem reads, result shapes and no-return, syntax and runtime errors, and two tokenized blocking sources. The runner writes distinct filesystem markers in the compilation workspace, source parent, native overrides, and Wire roots. The Wire fixture supplies identity, a deterministic operation failure, compilation and block barriers, connection IDs, and a fresh survival probe.
- Per-attempt `result.json` records the Run ID, source, admission, native terminal and raw output, normalized successful JSON, and correlated Wire binding events. The existing bridge and Wire traces retain ordering and partial evidence. Required outcomes remain failed when a terminal observation or resource release is missing.

A startup cancellation takes place while the specific Wire compile request is held. After native Stop is dispatched the runner allows the compile request to drain, then checks cancelled output, no invocation, graceful release, and later reuse. During active cancellation the handler must exit and its binding must close before any harness release of the block. The isolation cases check surviving Debug Locals and sibling Run output before the application probe.

Local compile and runtime diagnostics include a source location. With the pinned Wire path, the compile and runtime failure summaries omit the remote location and underlying operation message. The scenarios retain the native summaries, match the failed source to its connection, and capture the failing operation independently. The pinned no-return program renders JSON null in both editors. Formatter and feedback tests cover absent content independently. Same-document concurrency, platform path rejection, and editor-specific UI remain covered by the native suites. The native saved-edit and basic hosted-output cases are potential consolidation candidates once the shared suite qualifies across platforms.

### Execution qualification on December 1, 2026

Qualification used macOS 26.7.3 arm64, VS Code 1.95.0, IntelliJ IDEA Ultimate IU-262.8665.337, and `ferretd` 1.0.0-alpha.15. The shared and first VS Code runs used Go 1.27.4. Later validation selected Go 1.26.0 for Editorium and Go 1.26.1 for the fixture via `GOTOOLCHAIN=go1.26.0+auto`. VS Code used Node.js 26.13.1. Gradle ran with Temurin 25.0.4.1. Linux, Windows, and execution in installed distributions remain unqualified.

| Check | Observed result |
| --- | --- |
| Repeated execution | The unscoped suite and two scoped repeats passed all eleven cases per editor. A fourth VS Code run also passed after tightening cancelled-output checks, which were included in the last JetBrains repeat. All 44 VS Code and 33 JetBrains attempt records report clean shutdown. |
| Cancellation and isolation | Both editors reported cancellation while the held compile was drained, with no invocation on that connection. Active Stop interrupted the bound token and the associated connection closed and released. The sibling Run returned `"sibling"`, the suspended Debug session still showed `answer = 41.5`, and the fresh application probe returned `73`. JetBrains provided exit code `130` and VS Code provided its cancellation output. |
| Negative assertions | The focused Go checks rejected incorrect value and type, normalized Wire paths, result payload on cancellation, and missing release or terminal evidence. A sibling terminal could not satisfy the target Run. A temporary Go overlay changed `42` to `43` in the local execution expectation. The same assertion failed in each real editor at the terminal phase, retained the actual `42` and raw output, and completed cleanup. |
| Shared regressions | Both editors passed all seven language cases and the debugger breakpoint-inspection case. Both VS Code isolation cases passed again after review. |
| Native regressions | VS Code passed 225 unit tests, its daemon smoke test, and 45 integration tests. JetBrains passed 244 unit/platform tests and 51 live integration tests. The Windows-only process argument decoder test was skipped by its host assumption. |
| Distribution checks | The darwin-arm64 VSIX and universal JetBrains ZIP built and passed their package checks. The VSIX bundle matched the production build with 320 inputs and excluded the drivers and fixtures. The ZIP contained six daemon payloads and 26 JARs. The ZIP and all of its JARs excluded the test infrastructure. Plugin Verifier reported compatibility for all four configured IDE builds. |

Commands used for the shared and tooling checks. The last two Make invocations used the temporary overlay described above and returned failure as intended.

```sh
(cd tools/editorium && go test -count=1 ./... && go vet ./...)
(cd tools/editorium && go test -count=1 ./internal/conformance -run '^TestExecution')
(cd fixtures/wire-host && go test ./...)
make test SUITE=conformance CASE=execution
make test vscode SUITE=conformance CASE=execution
make test jetbrains SUITE=conformance CASE=execution
make test vscode SUITE=conformance CASE=execution.isolation
make test vscode SUITE=conformance CASE=language
make test jetbrains SUITE=conformance CASE=language
make test vscode SUITE=conformance CASE=debugger
make test jetbrains SUITE=conformance CASE=debugger
GOFLAGS="-overlay=$PWD/.dist/execution-validation/wrong-result-overlay.json" make test vscode SUITE=conformance CASE=execution.local
GOFLAGS="-overlay=$PWD/.dist/execution-validation/wrong-result-overlay.json" make test jetbrains SUITE=conformance CASE=execution.local
```

Native and distribution commands used the existing Make targets.

```sh
make test vscode
make test jetbrains
make lint vscode
make lint jetbrains
make package vscode TARGET=darwin-arm64
make package-check vscode TARGET=darwin-arm64
make package jetbrains
make package-check jetbrains
```

The development run retained command logs in `.dist/execution-validation` and per-attempt evidence in `.dist/conformance`.

## Shared runtime management scenarios

The Go registry runs twelve runtime cases for eight contracts. VS Code uses its workspace setting, Quick Pick, and registered commands. JetBrains uses the production settings form, the runtime picker in the native Run configuration, and its registered runners. The runner uses picker evidence for the selection and correlates Run output or suspended Debug Locals with the workspace marker or the intended application's marker and Wire connection. [Shared runtime cases](../../tools/editorium/internal/conformance/runtime_scenarios.go) · [Runtime query fixtures](../../fixtures/conformance/runtime)

The active transition cases keep a Run held at an application barrier and Debug suspended while changing the path or the bytes. `runtime.config-change.contents` detects the edit through Debug first. `runtime.config-change.contents.run-first` tries Run first. The two `runtime.config-change.contents.idle` cases test the same orders after the original execution has finished. Each contents case tries its designated launch before inspecting discovery state. JetBrains Run verifies the adopted fingerprint during preparation and again before session acquisition. The adopted fingerprint survives daemon loss. Same-path staleness requires explicit Reload, and operations already bound to the original generation finish on that generation.

VS Code reports busy Reload through a command notification. Its test host records native error and warning calls within the Reload command and within the Debug configuration callbacks for each named probe. The calls still reach the editor, and messages from other actions cannot satisfy a probe. A Debug probe can also use its DAP response or the recognized startup dialog error returned by that launch. The path transition checks busy Reload while the original catalog is still ready, then checks it again after the configuration becomes pending. JetBrains exposes a disabled Reload button. After native completion and Stop in the active cases, the runner requires the original `serve` process to exit and validates the replacement catalog, process, and Wire binding. The malformed replacement case checks the startup diagnostic and absence of a live generation before repairing the file and invoking Reload again.

The runner records each expected Wire binding by application, operation, source, and Run token. After editor shutdown and fixture teardown drain the application event streams, the runner matches every connection and launch event against those expectations. This detects late events for rejected launches and replay while allowing later operations with their own observed bindings. The reconnect case retains close RPC warnings from the killed application, verifies ownership release through Reload and daemon retirement, and requires a single replacement binding for the new source and token. Suspended-debug host loss and fingerprint races retain their native coverage.

Per-attempt evidence includes revision paths and hashes, native picker observations, action outcomes, daemon snapshots, adapter and session identities, Run results and cleanup diagnostics, and a separate event stream for each application. Discovery retry retains the existing native tests until the harness can induce a recoverable discovery-only fault against a live replacement process.

### Runtime qualification on December 1, 2026

In the original PR #36 qualification, the editors differed when Run was the first launch after a same-path edit. The temporary reproduction inserted `s.rejectedRun("identity", "reload runtimes")` immediately before the Debug probe in `runtimeTransition` and ran `CASE=runtime.config-change.contents` for each editor. VS Code reported the fingerprint change and required Reload. JetBrains completed the new Run using application A and added no binding to B because it reused the active daemon snapshot. The original shared case detected the edit through Debug and then verified pending-state admission.

The development hosts used macOS 26.7.3 arm64, VS Code 1.95.0, IntelliJ IDEA IU-262.8665.337, and `ferretd` 1.0.0-alpha.15. Validation used Go 1.26.0 for Editorium and 1.26.1 for the Wire fixture, Node.js 26.13.1, and Temurin 25.0.4.1. Native Linux, Windows, and installed-editor runtime conformance await qualification.

| Check | Observed result |
| --- | --- |
| Shared runtime | The unscoped run passed all 18 attempts. Three scoped runs passed all nine cases on VS Code each time. Two scoped runs passed all nine cases on JetBrains each time. Both VS Code transition cases passed two further scoped repeats after the Reload observer switched to the notification center. All 67 passing attempts recorded clean harness and fixture teardown. |
| Transitions and reload | Each path and content case kept the held Run and suspended Debug on A. The original Debug retained its local value and adapter identity. Busy Reload left the generation in place. After native completion and Stop, Reload retired that daemon and the replacement Run reached B. Both editors surfaced the malformed configuration as a startup failure and adopted the repaired revision after explicit Reload. |
| Application loss and recovery | Both editors recorded a failed Run when A exited and retained its close diagnostics. Reload retired the original generation. B executed exactly one Run for the replacement source with result `{"marker":"B","token":"new-operation"}`. Its complete event history contained one connection and one invocation. |
| Negative assertions | Focused Go tests rejected a wrong default, premature adoption, incorrect provider and application, unexpected cancellation, unretired generation, missing release, and replay. A temporary Go overlay changed the expected provider to `conformance-wrong-provider` in the actual VS Code `runtime.configure` case. The assertion rejected observed `App (wire)` and all harness resources closed. A separate Run-first overlay reproduced the same-path difference above. |
| Shared regressions | Both editors passed all eleven existing execution cases and the original Wire breakpoint inspection case. |
| Native regressions | VS Code passed 225 unit tests, its daemon smoke test, and 45 integration tests. JetBrains passed 244 unit and platform tests and 51 integration tests. The Windows argument decoder test was skipped by its host assumption. |
| Lint and distribution | Both linters and package checks passed. The darwin-arm64 VSIX contained one daemon. The universal JetBrains ZIP contained six daemons and 26 JARs, and Plugin Verifier reported compatibility for all four configured IDE builds. An archive inspection confirmed that the VSIX, ZIP, and packaged JARs excluded the conformance drivers and fixtures. |

Validation used the following commands. The runtime domain ran once unscoped and repeated under each editor scope as described above. The wrong-provider overlay returned failure as intended. The Run-first overlay passed for VS Code and captured the JetBrains discrepancy as a failed assertion.

```sh
go -C tools/editorium test -count=1 ./...
go -C tools/editorium vet ./...
go -C tools/editorium test -count=1 ./internal/conformance -run '^TestRuntime'
GOWORK=off go -C fixtures/wire-host test -count=1 ./...
make test SUITE=conformance CASE=runtime
make test vscode SUITE=conformance CASE=runtime
make test jetbrains SUITE=conformance CASE=runtime
make test vscode SUITE=conformance CASE=runtime.config-change
make test vscode SUITE=conformance CASE=execution
make test jetbrains SUITE=conformance CASE=execution
make test vscode SUITE=conformance CASE=debugger
make test jetbrains SUITE=conformance CASE=debugger
make test vscode
make test jetbrains
make lint vscode
make lint jetbrains
make package vscode TARGET=darwin-arm64
make package-check vscode TARGET=darwin-arm64
make package jetbrains
make package-check jetbrains
python3 .dist/runtime-validation/inspect-packages.py vscode
python3 .dist/runtime-validation/inspect-packages.py jetbrains
GOFLAGS="-overlay=$PWD/.dist/runtime-validation/wrong-provider-overlay.json" make test vscode SUITE=conformance CASE=runtime.configure
GOFLAGS="-overlay=$PWD/.dist/runtime-validation/same-path-run-first-overlay.json" make test vscode SUITE=conformance CASE=runtime.config-change.contents
GOFLAGS="-overlay=$PWD/.dist/runtime-validation/same-path-run-first-overlay.json" make test jetbrains SUITE=conformance CASE=runtime.config-change.contents
```

Local command logs are in `.dist/runtime-validation`. The runner retains per-attempt reports and editor and fixture logs in `.dist/conformance`.

### Runtime admission follow-up on December 1, 2026

The permanent active Run-first case reproduced the original defect in IntelliJ IDEA before the Kotlin fix. The second Run completed with A's marker after the file was rewritten for B, even though the case required a Reload diagnostic. The corrected case runs in both editors without an overlay.

The initial VS Code observer tests seeded an old matching notification and verified that a silent launch timed out. They also observed identical successive messages and a changed reason, and preserved unexpected exceptions from the launch call. The Go runner tests accepted an empty first snapshot and rejected the unexpected binding once it arrived. They also rejected a wrong application, a binding before its action, and a replay, and accepted a correctly attributed later operation.

The VS Code validation workflow for PR #36 commit `1590159` originally recorded a cancelled macOS job with no steps and unavailable logs. The cancellation cause could not be established. The targeted macOS rerun and all six dependent distribution jobs passed. This run qualifies the original PR commit's hosted native workflow. The shared conformance evidence below comes from the local follow-up changes. [VS Code validation workflow](https://github.com/MontFerret/editorium/actions/runs/46754751408)

Local runs used macOS 26.7.3 arm64, VS Code 1.95.0, IntelliJ IDEA IU-262.8665.337, and the pinned `ferretd` 1.0.0-alpha.15. Initial VS Code attempts reached their assertions but timed out during Electron shutdown. A cancellation case that does not use the runtime notification observer reproduced the timeout. The successful shared VS Code runs used the same pinned executable with `--disable-gpu` through a local `EDITORIUM_VSCODE_TEST_EXECUTABLE` wrapper.

| Check | Observed result |
| --- | --- |
| Shared transitions | All five transition cases passed three consecutive runs per editor. The active cases retained the original Run and Debug bindings through busy Reload. After explicit Reload, the replacement Run reached B. In the active Run-first case each editor recorded two bindings on A, one on B, and zero for the rejected launches. |
| Shared regressions | Configuration, discovery, Reload, default and named selection, unavailable runtime, reconnection, execution cancellation, and execution isolation passed on both editors. All 26 final attempts per editor recorded clean teardown. |
| Focused tests | The Go runner package passed, including its runtime assertions under the race detector. JetBrains passed 55 targeted runtime, execution, and daemon recovery tests. VS Code passed three focused workbench observer tests, including the dialog used for a Wire unavailable error. |
| Lint and distribution | Both linters and package checks passed. The darwin-arm64 VSIX contained one daemon. The universal JetBrains ZIP contained six daemons and 26 JARs. The archive inspections found no test infrastructure entries, and the VS Code production bundle excluded the observer and driver markers. |

The follow-up used these validation commands. `CASE=runtime.config-change` selects all five transition cases. The Go runner used Go 1.26.0 for its focused checks. The live commands used Go 1.26.1 or `GOTOOLCHAIN=go1.26.0+auto` to satisfy the Wire fixture's minimum.

```sh
GOTOOLCHAIN=go1.26.0+auto go -C tools/editorium test -count=1 ./internal/conformance
GOTOOLCHAIN=go1.26.0 go -C tools/editorium test -count=1 ./internal/conformance -run '^TestRuntime' -v
GOTOOLCHAIN=go1.26.0 go -C tools/editorium test -race -count=1 ./internal/conformance -run '^TestRuntime'
GOTOOLCHAIN=go1.26.0 go -C tools/editorium vet ./internal/conformance
./extensions/jetbrains/gradlew -p extensions/jetbrains test \
  --tests '*FerretdRuntimeDiscoveryTest' --tests '*FerretExecutionClientTest' --tests '*FerretdDaemonRecoveryTest'
(cd extensions/vscode && npm run compile &&
  npm exec -- vscode-test --label integration --grep 'Conformance notification observer')
make test jetbrains SUITE=conformance CASE=runtime.config-change.contents.run-first  # before the fix
for editor in vscode jetbrains; do
  for pass in 1 2 3; do
    make test "$editor" SUITE=conformance CASE=runtime.config-change
  done
  for case_id in runtime.configure runtime.discover runtime.reload runtime.select-default runtime.select-named \
    runtime.unavailable runtime.reconnect execution.cancel execution.isolation; do
    make test "$editor" SUITE=conformance CASE="$case_id"
  done
done
make lint vscode
make lint jetbrains
make package vscode TARGET=darwin-arm64
make package-check vscode TARGET=darwin-arm64
make package jetbrains
make package-check jetbrains
python3 .dist/runtime-validation/inspect-packages.py vscode
python3 .dist/runtime-validation/inspect-packages.py jetbrains
artifact=extensions/vscode/dist/ferret-vscode-0.3.0-darwin-arm64.vsix
unzip -Z1 "$artifact"
if unzip -p "$artifact" extension/out/extension.js |
  rg -n -m 1 'Shared conformance bridge|Conformance notification observer|expected a fresh diagnostic matching'; then
  exit 1
fi
git diff --check
```

Follow-up command logs are in `.dist/runtime-admission-validation` with per-attempt evidence in `.dist/conformance`. Shared conformance on Linux, Windows, and installed editors still awaits qualification. The shared `runtime.retry` contract remains open.

### Conformance review follow-up on December 1, 2026

The notification-center observer could accept a matching message published late by an earlier action. Four focused VS Code tests exercised the scoped recorder, including a visible stale message, a prior action publishing during a silent probe, identical and different diagnostics, and unexpected launch exceptions. The shared path transition also verifies that a busy Reload leaves the ready `App` catalog and the original daemon in place.

The Wire teardown test runs a child through the fixture scanner and the runtime environment's normal close. The child emits an extra connection only after stdin reaches EOF. The initial snapshot accepts the legitimate binding. Final cleanup rejects the extra connection and accepts the control without it. A temporary Go overlay that omitted final history validation made the late-event test fail with `late connection did not fail teardown`.

All five transitions passed three consecutive final runs per editor. Malformed Reload, unavailable runtime, and reconnect also passed on both editors. The 18 final attempts per editor recorded clean teardown. The Go conformance package, focused race tests, ten repetitions of the teardown regression, and Go vet passed. VS Code lint and both package commands passed. Archive inspection found one daemon in the darwin-arm64 VSIX and confirmed that the archive and production bundle excluded the recorder and driver.

The review follow-up used the same macOS arm64 editor builds and pinned daemon. VS Code again used the local `--disable-gpu` wrapper. Command logs use the `review-fix-` prefix in `.dist/runtime-admission-validation`.

```sh
GOTOOLCHAIN=go1.26.0+auto go -C tools/editorium test -count=1 ./internal/conformance
GOTOOLCHAIN=go1.26.0 go -C tools/editorium test -race -count=1 ./internal/conformance -run '^TestRuntime'
GOTOOLCHAIN=go1.26.0 go -C tools/editorium test -count=10 ./internal/conformance -run '^TestRuntimeTeardownDrainsLateBindings$'
GOTOOLCHAIN=go1.26.0 go -C tools/editorium vet ./internal/conformance
(cd extensions/vscode && npm run compile)
(cd extensions/vscode && npm exec -- vscode-test --label integration --grep 'Conformance notification observer')
export GOTOOLCHAIN=go1.26.0+auto
for editor in vscode jetbrains; do
  for pass in 1 2 3; do
    make test "$editor" SUITE=conformance CASE=runtime.config-change
  done
  for case_id in runtime.reload runtime.unavailable runtime.reconnect; do
    make test "$editor" SUITE=conformance CASE="$case_id"
  done
done
make lint vscode
make package vscode TARGET=darwin-arm64
make package-check vscode TARGET=darwin-arm64
python3 .dist/runtime-validation/inspect-packages.py vscode
git diff --check
```

### Qualification of the committed admission fix

On commit `f39a3d3`, VS Code 1.95.0 and IntelliJ IDEA IU-262.8665.337 each passed six further shared attempts on macOS arm64 with `ferretd` 1.0.0-alpha.15. Both editors passed default and named runtime selection, startup and active Run cancellation, and Run/Debug and sibling Run isolation. All 12 attempt reports identify the commit and record clean teardown for every owned resource.

The JetBrains runs used Temurin 25.0.4.1. The VS Code runs used the pinned executable with the local `--disable-gpu` wrapper. Command logs use the `closeout-` prefix in `.dist/runtime-admission-validation`. Per-attempt reports remain in `.dist/conformance`.

```sh
export GOTOOLCHAIN=go1.26.0+auto
export GOCACHE="$PWD/.dist/runtime-admission-validation/go-build"
export EDITORIUM_VSCODE_TEST_EXECUTABLE="$PWD/.dist/runtime-admission-validation/vscode-without-gpu"
export EDITORIUM_VALIDATION_PINNED_ELECTRON="$PWD/extensions/vscode/.vscode-test/vscode-darwin-arm64-1.95.0/Visual Studio Code.app/Contents/MacOS/Electron"
for editor in vscode jetbrains; do
  for case_id in runtime.select-default runtime.select-named execution.cancel execution.isolation; do
    make test "$editor" SUITE=conformance CASE="$case_id"
  done
done
```

Hosted VS Code validation on `f39a3d3` passed the native Linux, macOS, and Windows jobs and all six distribution jobs. The earlier macOS cancellation remains unexplained after the successful rerun recorded above. [VS Code validation](https://github.com/MontFerret/editorium/actions/runs/46788202298)

Hosted JetBrains validation on `f39a3d3` passed Linux, macOS, and packaging. The initial Windows job failed with a 10-second timeout in `FerretInspectionPlatformTest.testRealTreeRetryKeepsEarlierRowsAndReplacesErrorLink`, an existing XDebugger platform test. A targeted rerun of the Windows job on the same commit passed the Go runner checks, Windows cleanup repetitions, and native plugin tests. The timeout did not recur, and its cause remains undetermined. [Initial Windows job](https://github.com/MontFerret/editorium/actions/runs/46788201920/job/143143563634) · [Windows rerun](https://github.com/MontFerret/editorium/actions/runs/46788201920/job/143154517328)

Shared conformance on Linux, Windows, and installed editors still awaits qualification. The shared `runtime.retry` contract remains open.

## Capability policy and reporting

The Go integration catalog registers an editor's host adapter, profile, and
capability policy. The case registry owns its fixtures, required native driver
operations, and the behavioral aspects exercised. The inventory above owns the
contract descriptions and references to native coverage. A required contract
needs an executable observation for every required shared aspect or a documented
gap. The reporter shows shared coverage, partial coverage, complementary native
evidence, and execution outcomes.

| Outcome | Meaning |
| --- | --- |
| Passed | The behavioral observations and owned-resource cleanup succeeded. |
| Failed | An assertion, integration behavior, or cleanup failed. |
| Unsupported | Central policy declares the capability inapplicable. |
| Accepted coverage gap | An explicit exception names a mandatory native regression. Its execution has a separate outcome and report path. |
| Missing evidence | A planned result, native suite, or required report did not arrive. |
| Not implemented | A required scenario, product capability, or native driver operation is missing. |
| Blocked | A prerequisite prevented trustworthy execution. |
| Not executed | The case was filtered, the worker was cancelled, or its result is missing. |

A driver reports its implemented operations at handshake. The central policy
alone owns applicability. Every workflow writes its expected matrix before the
workers start and joins it to results from the same revision and run attempt.
A required missing, failed, or blocked outcome prevents qualification.
During observation, native tests and packaging still gate validation. Observe
the independent qualification outcome in the conformance report.

### Profiles and artifacts

| Profile | Scope |
| --- | --- |
| Development | The current host, selected editors, and an optional case ID or domain. |
| PR | Required scenarios on each hosted target for every affected production editor. Vim uses a dedicated, strict PR profile. |
| Admission | Every production editor and all hosted targets on one clean candidate. The report always requires a passing verdict. |
| Release | All required targets for the integration at the tagged revision. Local release preflight records the base revision and proposed manifest blobs for the current host. |

The Editorium validation workflow delegates affected-editor selection to Go. A
change to shared cases, fixtures, tooling, schema inputs, daemon pin, or policy
selects both editors. A change owned by one editor selects that editor. All
selected hosts run independently with fail-fast disabled.

CI failures must be actionable without downloading artifacts. Open the report
job log for the qualification verdict, outcome totals by editor and platform,
scenario diagnostics, and missing or invalid evidence. The workflow run Summary
shows the same consolidated Markdown on pass and failure. Annotations highlight
a limited number of specific findings. If the publication step reports a
missing summary, check the preceding generation and setup logs for the cause.
The report and its diagnostics are published before artifact upload.

For detailed inspection or replay, download `conformance-report-<scope>-<attempt>`
for `report.json`, `summary.md`, `coverage.md`, `conformance.md`, and `jobs.jsonl`. Each hosted
worker requires exactly one completed, successful Actions job from the planned
run and attempt. Missing job evidence prevents qualification. The coverage matrix describes
registered observations and complementary tests. The conformance matrix records
actual outcomes. Worker artifacts named `conformance-worker-<worker>-<attempt>`
contain the original attempts. Vim uses `vim-conformance-worker-<worker>-<attempt>`.
Worker records include setup, daemon and
fixture build timings, and available cache hits. For a blocked or missing cell,
check the worker status and setup steps first, then the attempt's failure phase
and logs. Use a full workflow rerun for a fresh qualification attempt.

To download artifacts, sign in to GitHub with repository read access and use the
run's Artifacts section, or run `gh run download <run-id> -n <artifact-name>`
with authenticated GitHub CLI access. Use the artifact name for the relevant
attempt. Artifacts are available until their configured expiration.

Reproduce a specific case with `make test vscode SUITE=conformance CASE=debugger.frames-and-inspection`
or replace `vscode` with `jetbrains`. To verify hosted evidence, check out
the revision recorded in the plan. From the same workflow attempt, extract
the plan into `.dist/conformance/plan/`, the report into `.dist/conformance/report/`,
and each worker artifact into its own subdirectory of `.dist/conformance/results/`.
Run from the clean repository root:

```sh
go -C tools/editorium run . conformance report \
  --plan "$PWD/.dist/conformance/plan/plan.json" --results "$PWD/.dist/conformance/results" \
  --jobs "$PWD/.dist/conformance/report/jobs.jsonl" \
  --out "$PWD/.dist/conformance/verification" --require-pass
```

### Adding cases and editors

For new observable common capabilities and common regressions, add or update a
shared scenario, declare the affected contract and aspects, add fixture files
and required driver operations, and run the scenario through each affected
native driver. Add a matching inventory row for each new contract. Keep
editor-specific behavior in native tests.

To onboard an integration, register its native operation handler, host adapter,
and test profile in the Go catalog. Declare the initial capability policy and
implement the native driver operations for its applicable cases. Unavailable
capabilities require an explicit policy disposition. The synthetic language-only
test exercises this path without starting a debugger fixture.

### Approval and rollout

VS Code and JetBrains are in observation. On the current catalog a full run
plans 41 shared cases for each of two editors on Linux amd64, macOS arm64 and
Windows amd64. Each of the six workers also owes two native test results.
The report therefore expects 246 shared executions and 12 native gap results.
Signature help and document symbols are optional inventory items.

The Go catalog declares the exact native suite, test name and report for
`runtime.retry` and `debugger.cancel-inspection`. Each exception records the
editor build, platform, reason and retirement condition. Unsupported contracts
require a policy rationale. A driver handshake can report a missing operation
but cannot authorize a policy exception.

**Read native evidence.** Each schema 3 worker artifact contains the shared
attempts and a fresh `native-*/` directory with the original Mocha JSON or
Gradle JUnit XML. Its `native.json` identifies the worker, source revision,
protocol, run attempt, observed daemon archive digest, suite outcome, duration
and report hashes. The reporter checks the original suite inventory and the
named tests. A skipped, missing, duplicated or retried required regression
fails the native worker, including during observation. Completion replay checks
each edited document revision, expected candidate, and accepted text against
the live scenario. Read older artifacts with their recorded checkout.
Unfiltered enforced local tests and release preflight capture the native
suite once alongside their shared results.

**Collect admission evidence.** Dispatch the existing **Editorium validation**
workflow twice at the same final commit. Use separate run IDs and first
attempts. The admission profile ignores PR path filtering. It runs packaging
and both native suites with the shared matrix, records original failures, and
uses strict aggregation. Keep the plan, all worker artifacts, the report and
links to both runs. Strictly replay each report from the clean candidate
checkout using the command above with `--expect-scope editorium --expect-profile admission`.
Check the candidate SHA, job conclusions, platform matrix, native evidence,
cleanup and package checks. A changed candidate starts a new pair.

For targeted Linux verification select **JetBrains validation** with profile
`language-cleanup`. It exercises `language.diagnostics`, `language.file-recognition` and
`language.lifecycle` in independent development hosts and retains all three
attempts. Locally run `make test jetbrains SUITE=conformance CASE=language.file-recognition`.
The project-closing listener asks the native LSP manager to stop Ferret clients
while the project's analyzer is available. The lifecycle case independently
observes the server process exit.

For Windows signature help and File Structure navigation, dispatch **JetBrains
validation** with profile `language-insight-windows`. It runs both shared cases,
checks their results against the selected commit, and retains the native traces.

**Promotion and releases.** Record both complete hosted runs and a read-only
release-profile rehearsal in the maintainer decision. Only a maintainer enables
the catalog's enforcement setting and selects the existing conformance check
for branch protection. Routine PRs continue using the affected-editor plan.
Tagged release validation reports the tagged commit and editor scope. Failure
of an enforced aggregate prevents publication through the existing validation
dependency. Installed VSIX receipts and JetBrains signing and tag verification
remain part of publication. Marketplace recovery uses the verified original
release assets. A full fresh workflow attempt collects new qualification
evidence after an interrupted qualification.

See the [enforcement admission record](conformance-admission.md) for the
stabilization evidence, required checks and rollback procedure.


### Hosted observation record

Both Windows drivers passed the complete shared suite, including frame selection
and source navigation, on their respective reruns. VS Code and JetBrains also
each passed their macOS workers on separate revisions. Each result applies to
its own manifest and revision. [VS Code Windows and macOS](https://github.com/MontFerret/editorium/actions/runs/46974330451) · [JetBrains Windows](https://github.com/MontFerret/editorium/actions/runs/46969369506) · [JetBrains macOS](https://github.com/MontFerret/editorium/actions/runs/46972194330)

Two JetBrains Linux runs recorded duplicate native highlights for a single
diagnostic in `language.diagnostics`, and an IntelliJ project-disposal error
from the LSP client manager in `language.file-recognition`. Reproduce the
diagnostic synchronization and project shutdown independently before activating
the JetBrains gate. Earlier dependency rate limits and runner cancellations
also left required cells unverified. [First Linux observation](https://github.com/MontFerret/editorium/actions/runs/46969369506) · [Second Linux observation](https://github.com/MontFerret/editorium/actions/runs/46973703721)

The reporting model below describes how the registry and policy determine qualification independently of what a driver claims to support. It is the reporting design, not a claim that the full cross-host qualification gate is already active.

```mermaid
flowchart TD
    R["Case registry and contract IDs"] --> X["Expected case / editor / OS cells"]
    P["Central capability policy"] --> X
    I["Integration catalog"] --> X
    A["Executed attempts and evidence"] --> J["Join expected cells to results"]
    X --> J
    J --> C["Coverage matrix: executable contracts"]
    J --> M["Conformance matrix: observed outcomes"]
    M --> Q{"All required cells passed?"}
    Q -->|Yes| Y["Qualifies selected scope"]
    Q -->|No| F["Qualification incomplete or failed"]
    M --> V["Visible optional outcomes, limitations and missing results"]
```

## Repository integration and roadmap

1. **Local vertical slice implemented.** The Make test operation supports optional `SUITE=conformance` and `CASE` selection. `make test SUITE=conformance` selects all eligible integrations, `make test vscode SUITE=conformance` selects one, and `make test jetbrains SUITE=conformance CASE=debugger` selects the debugger domain. Accept a full case ID or a complete dot-delimited domain prefix. Reject unknown suites and empty matches. Keep today's unfiltered commands and native suites working throughout. Demonstrate the same case on both editors, including independent repeat runs and evidence on failure.
2. **Qualify across hosts.** Run the slice in the existing three-OS test jobs with fail-fast disabled. Use Xvfb where the workbench needs a display. Share binary acquisition, dependency caches, and fixture compilation. Initially isolate each case. Reuse an editor worker for later cases only when teardown proves the next case starts with clean settings, documents, sessions, and processes. Include both workflows when shared scenarios, fixture inputs, policy, orchestration, or the daemon pin change. Editor-only drivers can select their own workflow.
3. **Adopt the gate.** Once reproducible on all target hosts, include required cases in normal scoped/unscoped test runs and carry their results through existing tag qualification. A daemon upgrade reruns both editors against the same pin, linked fixture modules, and matching schemas. Preserve the distinction between development-host evidence and installed VSIX/ZIP acceptance tied to the artifact digest. Keep signing, publishing, and recovery outside the conformance runner.
4. **Expand by contract.** Add local and hosted Run with bindings, directory semantics, failures, and results. Then exercise cancellation, overlapping operations, and host loss with deterministic barriers. Add debugger page bounds, unknown totals, stale replies, and cancellation after each editor exposes a trustworthy native observation. Consider native signature help and document symbols after the language milestone. Revisit duplicated native assertions case by case. Future editors implement only applicable capabilities and can use their own native automation and lifecycle.

[catalog]: ../../tools/editorium/extensions.go
[catalog-test]: ../../tools/editorium/extensions_test.go#L8
[host]: ../../fixtures/wire-host/main.go
[host-barriers]: ../../fixtures/wire-host/barriers.go
[host-events]: ../../fixtures/wire-host/events.go
[host-module]: ../../fixtures/wire-host/go.mod
[host-rows]: ../../fixtures/wire-host/inspection_rows.go
[j-adapter]: ../../tools/editorium/jetbrains.go#L58
[j-apply]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/integration/FerretNativeInspectionIntegrationTest.kt#L325
[j-binary]: ../../extensions/jetbrains/src/main/kotlin/org/ferretlang/jetbrains/daemon/FerretdBinary.kt
[j-bind]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/integration/FerretExecutionIntegrationTest.kt#L394
[j-bp]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/integration/FerretNativeDebugIntegrationTest.kt#L37
[j-cancel-page]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/integration/FerretCollectionInspectionIntegrationTest.kt#L138
[j-ci]: ../../.github/workflows/jetbrains-validation.yml
[j-concurrent-directory]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/integration/FerretExecutionIntegrationTest.kt#L352
[j-configurable]: ../../extensions/jetbrains/src/main/kotlin/org/ferretlang/jetbrains/runtime/FerretRuntimeConfigurable.kt
[j-directory]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/integration/FerretHostedExecutionIntegrationTest.kt#L21
[j-empty]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/execution/FerretExecutionOutputFormatterTest.kt#L26
[j-errors]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/integration/FerretExecutionIntegrationTest.kt#L432
[j-fingerprint]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/daemon/FerretdRuntimeDiscoveryTest.kt#L338
[j-first-use]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/daemon/FerretdRuntimeDiscoveryTest.kt#L59
[j-frame-eval]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/integration/FerretNativeInspectionIntegrationTest.kt#L284
[j-frame-launch]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/integration/FerretNativeInspectionIntegrationTest.kt#L355
[j-gradle]: ../../extensions/jetbrains/build.gradle.kts
[j-groups]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/integration/FerretCollectionInspectionIntegrationTest.kt#L86
[j-host]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/integration/WireHost.kt
[j-hosted-debug]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/integration/FerretNativeInspectionIntegrationTest.kt#L79
[j-hosted-run]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/integration/FerretNativeRunIntegrationTest.kt#L29
[j-inline]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/integration/FerretNativeInspectionIntegrationTest.kt#L184
[j-language]: ../../extensions/jetbrains/README.md#language-intelligence
[j-late]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/debugger/FerretInspectionPlatformTest.kt#L390
[j-launch]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/integration/NativeFerretLaunch.kt
[j-loss]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/integration/FerretHostedExecutionIntegrationTest.kt#L120
[j-lsp-binary]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/lsp/FerretLspClientDescriptorTest.kt#L90
[j-lsp-format]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/lsp/FerretLspClientDescriptorTest.kt#L28
[j-lsp-provider]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/lsp/FerretLspIntegrationProviderTest.kt#L19
[j-nav]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/integration/FerretNativeDebugIntegrationTest.kt#L124
[j-offline]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/integration/FerretExecutionIntegrationTest.kt#L30
[j-offline-run]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/integration/FerretExecutionIntegrationTest.kt#L55
[j-package]: ../../tools/editorium/jetbrains.go#L222
[j-parameters]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/integration/FerretDapInspectionIntegrationTest.kt#L46
[j-picker]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/runtime/FerretRuntimePickerTest.kt#L20
[j-position]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/debugger/FerretDebuggerPlatformTest.kt#L50
[j-reads]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/integration/FerretCollectionInspectionIntegrationTest.kt#L61
[j-real-dap]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/integration/RealDapLaunch.kt
[j-real-run]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/integration/RealExecutionTestCase.kt
[j-recognition]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/lang/FerretLanguageFileTypeTest.kt#L16
[j-reconnect]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/integration/FerretHostedExecutionIntegrationTest.kt#L92
[j-release]: ../../.github/workflows/release-jetbrains.yml
[j-retry]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/daemon/FerretdRuntimeDiscoveryTest.kt#L101
[j-runtime-guide]: ../../extensions/jetbrains/README.md#project-runtimes
[j-save]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/integration/FerretNativeRunIntegrationTest.kt#L74
[j-sessions]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/integration/FerretNativeInspectionIntegrationTest.kt#L337
[j-settings]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/runtime/FerretRuntimeSettingsTest.kt#L20
[j-smoke]: ../../extensions/jetbrains/README.md#smoke-test-the-packaged-plugin
[j-steps]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/integration/FerretDapIntegrationTest.kt#L45
[j-stop-debug]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/integration/FerretHostedExecutionIntegrationTest.kt#L79
[j-stop-run]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/integration/FerretHostedExecutionIntegrationTest.kt#L55
[j-tree]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/debugger/FerretInspectionPlatformTest.kt#L170
[j-tree-pages]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/debugger/FerretInspectionPlatformTest.kt#L86
[j-unknown]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/debugger/FerretInspectionPlatformTest.kt#L265
[j-watch]: ../../extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/integration/FerretNativeInspectionIntegrationTest.kt#L136
[make]: ../../Makefile
[pin]: ../../ferretd.json
[record]: ../../extensions/jetbrains/docs/debugger-validation.md#november-28-2026-paginated-inspection
[release]: ../../tools/editorium/release.go#L215
[v-adapter]: ../../tools/editorium/vscode.go#L81
[v-bind]: ../../extensions/vscode/src/integration/execution.test.ts#L721
[v-cancel-page]: ../../extensions/vscode/src/test/debug-adapter.test.ts#L52
[v-caps]: ../../extensions/vscode/src/integration/lsp.test.ts#L55
[v-ci]: ../../.github/workflows/vscode-validation.yml
[v-cli]: ../../extensions/vscode/.vscode-test.mjs
[v-config-change]: ../../extensions/vscode/src/integration/wire-debug.test.ts#L383
[v-daemon-smoke]: ../../extensions/vscode/scripts/daemon-smoke.mjs
[v-diag]: ../../extensions/vscode/src/integration/lsp.test.ts#L13
[v-directory]: ../../extensions/vscode/src/integration/wire-debug.test.ts#L426
[v-duplicate]: ../../extensions/vscode/src/integration/execution.test.ts#L1040
[v-empty]: ../../extensions/vscode/src/test/execution-feedback.test.ts#L252
[v-errors]: ../../extensions/vscode/src/integration/execution.test.ts#L912
[v-f5]: ../../extensions/vscode/src/integration/wire-debug.test.ts#L161
[v-fixtures]: ../../extensions/vscode/test/fixtures
[v-format]: ../../extensions/vscode/src/integration/lsp.test.ts#L141
[v-gate]: ../../extensions/vscode/src/integration/held-variable-reply.ts
[v-grammar]: ../../extensions/vscode/src/test/grammar.test.ts#L172
[v-groups]: ../../extensions/vscode/src/integration/wire-debug.test.ts#L136
[v-host]: ../../extensions/vscode/src/integration/wire-host.ts
[v-inline]: ../../extensions/vscode/src/integration/inline-debug-launch.ts
[v-installed]: ../../extensions/vscode/src/installed-test/installed.integration.test.ts#L7
[v-installed-script]: ../../extensions/vscode/scripts/test-installed.mjs
[v-launch]: ../../extensions/vscode/src/integration/debug.test.ts#L118
[v-loss]: ../../extensions/vscode/src/integration/wire-debug.test.ts#L496
[v-lsp-restart]: ../../extensions/vscode/src/test/server.test.ts#L201
[v-observer]: ../../extensions/vscode/src/integration/debug-observer.ts
[v-offline]: ../../extensions/vscode/src/integration/execution.test.ts#L617
[v-package]: ../../tools/editorium/vscode_vsix.go#L27
[v-page]: ../../extensions/vscode/src/integration/wire-debug.test.ts#L123
[v-picker]: ../../extensions/vscode/src/test/runtime-picker.test.ts#L10
[v-picker-impl]: ../../extensions/vscode/src/runtime/picker.ts
[v-process]: ../../extensions/vscode/src/integration/ferretd-processes.ts
[v-recognition]: ../../extensions/vscode/src/test/extension.test.ts#L498
[v-release]: ../../.github/workflows/release-vscode.yml
[v-retry]: ../../extensions/vscode/src/test/runtime-coordinator.test.ts#L244
[v-runtime-guide]: ../../extensions/vscode/README.md#runtime-catalog
[v-stale]: ../../extensions/vscode/src/integration/wire-debug.test.ts#L145
[v-stop-run]: ../../extensions/vscode/src/integration/wire-debug.test.ts#L473
[v-survivors]: ../../extensions/vscode/src/integration/wire-debug.test.ts#L321
[v-view]: ../../extensions/vscode/src/integration/variables-view.ts
[v-wire]: ../../extensions/vscode/src/integration/wire-debug.test.ts#L14
[v-workspace]: ../../extensions/vscode/test/fixtures/multi-root.code-workspace
