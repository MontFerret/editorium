# What a runtime switch changes in each editor

In one VS Code window and one IntelliJ project, the saved program returned `73` when launched on `App` and failed with `UnresolvedSymbol` when launched on `local`. Both editors continued to show an empty diagnostic list, a generic type on hover, no signature help and no matching completion for the application function. The `math::abs` control produced documentation, a signature and a completion in both editors. Classic Vim ran the application function and supplied lexical highlighting. Its Ferret integration has no live FQL language service. [Native observations](../../../fixtures/investigations/runtime-analysis/editors/observations.jsonl) · [Investigation and dependency inventory](../runtime-aware-language-analysis.md)

## Capability and consistency matrix

**Verified** means observed through the editor operation specified below. **Partial** identifies a working subset or an observation limited to one boundary. **Unsupported** identifies an absent path or a reproduced mismatch. **Source** marks implementation inspection. Each language observation concerns a local file-backed document. An edited, unsaved buffer and a never-saved document have different eligibility.

| Operation | VS Code | JetBrains | Classic Vim |
| --- | --- | --- | --- |
| Runtime discovery and selection | Verified. Native picker showed `App (wire)` and `local (native)`. The window remembers a workspace selection. A launch can override it. | Verified. The production settings editor populated the runtime combo and applied the choice to a Run configuration. A project supplies the applied daemon configuration. | Verified for selected `App` Run. The Vim session holds a selector. An empty selector follows the daemon default. Command-line runtime-name completion uses the last successful catalog. |
| Baseline language intelligence | Verified. The `math::` prefix produced `math::abs`. Hover included parameter and return documentation. The native signature provider returned `math::abs(number: Int \| Float)`. | Verified for lookup and Quick Documentation. The IDE's Parameter Info action issued a signature-help request and received the same label.  | Partial. File type and syntax loaded, including the lexical `ferretFunction` match. Live FQL diagnostics, completion, documentation and signatures are unsupported. |
| Selected runtime and custom symbols | Unsupported. `DEMO::IDE` yielded zero non-text candidates on `App` and `local`. Hover showed only `Type: any`. The signature provider returned no labels. | Unsupported. Zero Ferret LSP lookup entries in both selections, only `Type: any` in Quick Documentation, and an empty signature result from the native action. | Not applicable to live analysis. A function-like spelling matches the Vim syntax rule independently of membership in a runtime. |
| Diagnostics and unsaved text | Verified for syntax. An unsaved delimiter error after an emoji appeared at UTF-16 columns 14–15. Both `DEMO::IDENTITY` and `DEMO::MISSING` had empty diagnostics. | Verified for syntax. Same error and UTF-16 span in the editor and the versioned publication. Both calls had empty diagnostics. | Unsupported for live buffers. Failed Run diagnostics go to the output buffer. `:FerretRun` requires saved source. `:FerretRun!` explicitly authorizes a write. |
| Switching refreshes semantic information | Unsupported. The `App` to `local` switch preserved the LSP PID, existing document revision, hover and published diagnostics. New source revisions still received analysis. | Unsupported. The switch preserved the LSP PID, document handle, modification stamp and LSP version, with identical hover and visible diagnostics. | Not applicable. Runtime picker state can be refreshed independently of static file support. |
| Saved-source compile and execution | Verified. The same file returned `1` on the standard control and `73` for the hosted identity. The custom call failed on local. | Verified with the same three outcomes through the native Run executor. | Verified. Hosted Run returned `73` and the connected Wire host observed compilation, invocation and binding release. |
| Debug preparation | Source. The editor reserves the runtime generation and starts an owned DAP adapter. A nonempty resolved selector is sent on launch. | Source. The Debug runner admits the configured target, saves documents and launches an owned DAP process. | Unsupported. The current plugin registers Run, Cancel, Reload, Runtimes and Output. |
| Independently managed environments | Private `serve` and LSP children. A configurable executable or external Wire **runtime host** can be used. No external daemon attachment entry point was found. | Private project execution daemon, native LSP child and per-debug DAP process. A configured Wire runtime can be independently hosted. | Supports an explicit external **daemon** and independently hosted Wire runtimes. In attached mode an external owner registers the workspace and Vim owns its runs. |

## Production ownership

- **VS Code.** Activation constructs the language client, execution daemon, and runtime coordinator separately. The LSP selector accepts file-scheme Ferret documents and uses the selected executable with the `lsp` subcommand. The runtime coordinator caches descriptors per daemon/configuration generation and rejects late results for a retired generation. Neither the picker nor the Run override supplies a function registry or analysis target to the language client. Its override of connection-error notification presentation concerns startup errors. Run-specific mappings render diagnostics, including locations and related information, in execution feedback. [Activation](../../../extensions/vscode/src/extension.ts) · [LSP options](../../../extensions/vscode/src/language-client.ts) · [Target selection and cache](../../../extensions/vscode/src/runtime/coordinator.ts) · [Run diagnostics](../../../extensions/vscode/src/execution/feedback.ts) · [Debug launch](../../../extensions/vscode/src/debug/launch.ts)
- **JetBrains.** Opening a supported local Ferret file starts the project-wide native LSP client. Its descriptor selects the bundled executable and project working directory, and delegates formatting and language features to the platform. The runtime picker edits a Run configuration. The project connection manages startup configuration, catalog jobs, generations and leases for active launches. The two paths have no request carrying the chosen runtime from the picker to LSP. Run maps diagnostics separately into the native execution console. [LSP startup](../../../extensions/jetbrains/src/main/kotlin/org/ferretlang/jetbrains/lsp/FerretLspIntegrationProvider.kt) · [LSP descriptor](../../../extensions/jetbrains/src/main/kotlin/org/ferretlang/jetbrains/lsp/FerretLspClientDescriptor.kt) · [Project runtime management](../../../extensions/jetbrains/src/main/kotlin/org/ferretlang/jetbrains/daemon/FerretdDaemonConnection.kt) · [Run diagnostics](../../../extensions/jetbrains/src/main/kotlin/org/ferretlang/jetbrains/execution/FerretExecutionClient.kt) · [Debug preparation](../../../extensions/jetbrains/src/main/kotlin/org/ferretlang/jetbrains/debugger/FerretDebugRunner.kt)
- **Vim.** The built-in syntax rules match a namespace and a following function-shaped token. The plugin and ftplugin register runtime commands and editing options. The Vimscript catalog caches runtime descriptors and guards callbacks by request ID. The Go bridge checks the saved source fingerprint, workspace, runtime and daemon identity during Run preparation. Managed mode owns its child and registrations. Attached mode looks up an externally registered root and closes the requests, sessions and connections it acquired. The runtime-name catalog contains no FQL call metadata. [Syntax](../../../extensions/vim/syntax/ferret.vim) · [Commands](../../../extensions/vim/plugin/ferret.vim) · [Runtime picker](../../../extensions/vim/autoload/ferret/runtime.vim) · [Bridge launch and source checks](../../../extensions/vim/bridge/run.go) · [External ownership](../../../extensions/vim/bridge/external_test.go)
- The audited VS Code and JetBrains production clients expose the standalone language service's standard catalog results. No editor-maintained host function catalog, selected-runtime filtering, or rewriting to suppress unknown host functions was found in those paths. A clean publication for two different names originated in LSP. Generic TextMate/Vim highlighting, IDE word suggestions and run-output formatting have separate purposes. [Editor language conformance](../conformance-testing.md#language) · [Daemon language composition](https://github.com/MontFerret/ferretd/blob/v1.0.0-alpha.15/cmd/ferretd/lsp.go)

## Reproduce scenarios A–E

The host was macOS arm64. Editorium was `3ebef74cf6185241467c0846a288809440b754fa`. Its production integrations match its parent `a171f1ae31d48c862d463df366916597b449bffe`. The probe used the pinned `ferretd 1.0.0-alpha.15` archive with SHA-256 `622e5aa3c6593f491c179b15182242e17c31f035c96b1536e99ce2c09bc01c30`, and the matching native-plus-Wire configuration. The host registers `DEMO::IDENTITY` with arity one and no authored prose, parameter type or parameter name declaration. The expected minimum information is the known callable identity and arity. The built-in positive control additionally exercises authored metadata. [Function registration](../../../fixtures/wire-host/main.go) · [Daemon pin](../../../ferretd.json)

Start in an Editorium checkout containing these documents. The following commands apply the test instrumentation only to a disposable clone. They add one opt-in case that uses the existing runtime picker, native execution entry points, language drivers and real Wire host. Use the repository development prerequisites and acquire editor dependencies as for a local test. The recorded run used cached npm modules, the cached pinned VS Code installation and Gradle offline mode. [Probe patch](../../../fixtures/investigations/runtime-analysis/editors/native-probe.patch) · [Development dependencies](../../development.md)

~~~sh
repo=$(pwd)
(
set -e
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
git clone --quiet --no-hardlinks "$repo" "$scratch/editorium"
git -C "$scratch/editorium" checkout --quiet 3ebef74cf6185241467c0846a288809440b754fa
git -C "$scratch/editorium" apply --unidiff-zero \
  "$repo/fixtures/investigations/runtime-analysis/editors/native-probe.patch"
cd "$scratch/editorium"
npm ci --prefix extensions/vscode
make test vscode SUITE=conformance CASE=runtime.language-investigation
make test jetbrains SUITE=conformance CASE=runtime.language-investigation
make test vim SUITE=conformance CASE=execution.wire
)
~~~

The two desktop runs open one document named `language/analysis.fql`. The driver observes on-disk bytes after unsaved completion and diagnostic requests. It explicitly saves before each Run. It opens the native picker for each transition and records the Wire host compile, invocation and release for the successful `App` run. All three final attempts reported successful cleanup. An earlier VS Code harness attempt tried to select `App` with the picker closed. Opening discovery before each selection corrected the experiment. Both final desktop attempts started from the same fresh checkout with the retained patch applied. A negative-control VS Code run changed the expected standard-library signature to `wrong-probe-control`. It failed on the hover assertion and printed the actual signature and documentation. The final attempt IDs, individual responses and cleanup observations are retained in the [evidence extract](../../../fixtures/investigations/runtime-analysis/editors/observations.jsonl).

| Input or transition | Expected if analysis uses the chosen environment | Actual on both desktop editors |
| --- | --- | --- |
| A. Open `RETURN math::abs(-1)` on local, then edit to `RETURN math::ab` for completion | Standard information is available. Explicitly saved Run returns 1. | Both displayed standard docs and offered the qualified function. Signature help returned its documented signature. Run returned 1. |
| B. Select `App` and edit to `RETURN DEMO::IDENTITY(73)` | Execution and language queries can identify the registered callable. | Run returned 73. Visible diagnostics were empty. Hover displayed only `any`, no signature was returned and the `DEMO::IDE` prefix produced zero candidates. |
| C–D. Keep the same file open and switch from `App` to `local` | The same name now maps to a different callable set. Analysis can express the difference or report unavailable metadata. | Local Run failed with `[UnresolvedSymbol]` at line 1, column 8. The visible diagnostics remained empty and the language results were indistinguishable from `App`. The same language process served both. |
| E. Enter `RETURN DEMO::MISSING(73)`, then `return ["🙂", )]` without saving | Dirty source is analyzed while the saved identity program is preserved. | Both produced an empty publication and generic hover for the missing function, then a syntax error at zero-based columns [14, 15) for the malformed source. The saved bytes still contained the custom call. |

The same text immediately after the switch can legitimately reuse its last source-only diagnostic publication in these clients. The probes also issue new hover and signature requests, and edit for completion after the switch. Only new feature requests directly demonstrate how the server answers after the switch. VS Code collects non-text completion items from the provider command. JetBrains reads items supplied by native LSP from the actual lookup, so their positive control lists differ in length. JetBrains signature evidence is the response to the IDE's own Parameter Info action. The trace captures the reply before presentation in a parameter popup. [Native driver boundaries](../conformance-testing.md#running-the-shared-cases)

For Vim 9.1.1752, the unmodified `execution.wire` case used the saved `RETURN DEMO::IDENTITY(73)` fixture, observed result `73` and released the binding. A separate clean-Vim inspection loaded the actual plugin, opened that fixture, and observed filetype and syntax `ferret`, a `ferretFunction` group on `IDENTITY`, empty buffer-local `omnifunc` and `completefunc`, and five registered Ferret commands. The plugin, ftplugin, bridge dispatch and syntax sources account for the registered features. [Vim fixture](../../../fixtures/conformance/execution/wire.fql) · [Vim policy](../../../tools/editorium/vim_conformance.go)

~~~sh
cd "$repo"
(
set -e
vim_receipt=$(mktemp)
trap 'rm -f "$vim_receipt"' EXIT
EDITORIUM_VIM_RUNTIME="$PWD/extensions/vim" EDITORIUM_VIM_OUTPUT="$vim_receipt" \
  vim -N -u extensions/vim/test/startup.vim -U NONE -i NONE -n -es \
  '+runtime plugin/ferret.vim' '+edit fixtures/conformance/execution/wire.fql' \
  '+call writefile([json_encode({"filetype": &l:filetype, "syntax": b:current_syntax, "functionGroup": synIDattr(synID(1, 16, 1), "name"), "omnifunc": &l:omnifunc, "completefunc": &l:completefunc, "commands": getcompletion("Ferret", "command")})], $EDITORIUM_VIM_OUTPUT)' \
  '+qa!'
cat "$vim_receipt"
)
~~~

The baseline and matrix cover development hosts on macOS. Installed distributions, never-saved virtual documents, third-party Vim language clients and user-supplied daemon binaries were outside these runs. Source-revision acceptance in the shared driver and the stable PID on switching do not establish that a late result carrying a different semantic environment would be discarded. There is no native request with that environment identity in these builds.
