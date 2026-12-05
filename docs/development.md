# Development guidance

Paths and commands in this guide are relative to the repository root.

## Verification

Run Make from the repository root. Use `make help` for supported arguments,
`tools/editorium/go.mod` for Go requirements, and the extension manifests and
validation workflows for the Node, Java, Gradle, and editor versions. Native
checks use each integration's toolchain. See the [VS Code guide](../extensions/vscode/README.md),
[JetBrains guide](../extensions/jetbrains/README.md), and [Vim guide](../extensions/vim/README.md)
for setup.

| Scope | Existing checks |
| --- | --- |
| Focused conformance tooling | `go -C tools/editorium test -count=1 -v ./internal/conformance -run '^TestCaseSelection$'` |
| Ordinary pre-PR | `make test vscode` or `make test jetbrains` for the owning integration. Use unscoped `make test` for tooling and both integrations. Select `SUITE=native` for native-only testing. Ordinary tests include required conformance after activation on the qualified host. |
| Experimental Vim | `make test vim SUITE=native`, `make test vim SUITE=conformance`, `make package vim`, `make package-check vim`, `make test-installed vim`. |
| Shared language, execution, runtime, or debugger behavior | Select the relevant case or domain through `make test [extension ...] SUITE=conformance CASE=<id-or-domain>`. Use the [shared guide](architecture/conformance-testing.md#running-the-shared-cases) for case names, drivers, and output artifacts. |
| Protocol and distribution | Use `make proto-check <extension>` for schema/client drift. Select relevant `make package`, `make package-check`, and installed validation commands for distribution changes. Use CI for the supported platform coverage. |

A focused Go pass needs evidence that the selected case ran. A native
conformance pass needs the recorded case identity, host, editor version, daemon
version when used, and cleanup evidence from `result.json`. Use the native CI matrix
and installed-package checks for their separate evidence. An unknown
conformance selection must fail before native setup. The broader qualification
work is tracked in [Editorium #32](https://github.com/MontFerret/editorium/issues/32).

## Sources of truth

Use the most direct repository authority for facts that can change:

* `Makefile` owns the public monorepo command interface.
* `tools/editorium` owns command implementation, integration discovery,
  preparation, packaging, release behavior, CI matrices, and shared acquisition
  logic behind the Make interface.
* `ferretd.json` is the sole repository pin for the `ferretd` version bundled in
  distributions and the matching Ferret daemon protocol schemas.
* `.github/workflows/*` own CI, packaging, and editor-specific release automation.
* Each extension's manifest and build files own editor-specific metadata,
  dependencies, compatibility ranges, and package configuration.
* `tools/editorium/go.mod` owns the Go toolchain requirement, currently Go 1.26.
* `extensions/vscode/package.json` owns VS Code compatibility, dependencies, and
  npm scripts; VS Code CI currently uses Node.js 22.
* The JetBrains Gradle configuration owns the IntelliJ Platform and bytecode
  targets, currently IntelliJ Platform 2026.2 and Java 25; JetBrains CI runs on
  JDK 25.
* `shared/proto` owns editor-independent protocol inputs. VS Code and JetBrains
  each own their generated protocol-client output.
* Current code and tests own architecture and behavior. Historical notes, stale
  comments, old branches, and superseded scripts are not authoritative.
* `README.md`, `docs/`, and extension-local documentation describe supported
  product behavior and development workflows.

When descriptive documentation disagrees with code, manifests, Make targets, or
CI, verify the current implementation and correct the documentation rather than
copying stale values.

## Repository architecture

Editorium is an integration monorepo. Its primary responsibility boundary is:

```text
Ferret / ferretd
    |
    | protocols and process interfaces
    v
shared inputs + Editorium tooling
    |
    +--> VS Code adapter
    +--> JetBrains adapter
    +--> future editor adapters
```

The current integration state is intentionally asymmetric:

* VS Code provides a TextMate fallback, standard LSP-backed language features
  and formatting, gRPC-backed execution, and direct per-session `ferretd dap`
  debugging. Run and Debug share runtime selection, catalog discovery, and
  window activity reservations.
* JetBrains registers Ferret and `.fql` files, provides bundled-binary
  distribution and current-host executable resolution, and connects local files
  to a lazy project-wide JetBrains native LSP client running `ferretd lsp`.
  Native Run configurations use an independent authenticated project-scoped
  execution daemon and the JetBrains Run console. Debug uses the same persisted
  configuration through native XDebugger and LSP4J Debug, with one independently
  owned `ferretd dap` process per launch. Suspended frames provide lazy scopes,
  typed variables, expression evaluation, and native watches. Project settings support
  runtime catalog discovery. Run binds its daemon default or exact named runtime
  at session creation. Debug resolves the same selection for its independent
  adapter. Unconfigured default Debug uses built-in `local` directly.
* Both integrations consume the daemon version from `ferretd.json`; neither may
  introduce a separate editor-local pin.

The following invariants apply across the repository:

* Editor integrations adapt Ferret capabilities to editor APIs; they do not
  reimplement Ferret language semantics.
* `ferretd` owns LSP behavior exposed through editor language clients.
* `ferretd` owns DAP behavior exposed through editor debugger adapters.
* Normal Ferret execution semantics belong to Ferret/`ferretd`, not editor code.
* Ferret formatting semantics belong to Ferret/`ferretd`; integrations request
  formatting rather than maintaining a competing formatter.
* Shared protocol schemas are inputs. Each integration that consumes them owns
  its generated client artifacts and protocol adaptation.
* `ferretd.json` must remain the single version pin for bundled daemon binaries
  and matching daemon schemas.
* Repository-wide build, test, package, and release behavior belongs behind the
  root Make interface.
* Editor-specific implementation details must not leak into the generic
  repository tooling unless they are represented through the integration
  adapter/catalog abstraction.
* Packaging and release behavior must be deterministic and must validate the
  artifact actually being shipped.
* Refactors must not change user-visible editor behavior accidentally.

Begin in the subsystem that owns the requested behavior:

| Concern | Primary owner |
| --- | --- |
| Public monorepo commands | `Makefile` |
| Command implementation and integration dispatch | `tools/editorium` |
| Daemon/protocol version pin | `ferretd.json` |
| Shared protocol inputs | `shared/proto` |
| VS Code integration | `extensions/vscode` |
| JetBrains integration | `extensions/jetbrains` |
| Experimental Vim integration | `extensions/vim` |
| CI and editor publishing automation | `.github/workflows` |
| Repository-level overview and development documentation | `README.md`, `docs/` |
| Editor-specific product/development docs | integration-local docs |

Do not duplicate an owning layer's behavior in a consumer. If generic tooling
needs editor-specific behavior, extend the integration abstraction instead of
adding scattered editor-name conditionals.

For Vim debugger changes, run `make test vim SUITE=native` and
`make test vim SUITE=conformance CASE=debugger`. The full conformance suite
also exercises shared runtime transitions, concurrent Run/Debug, and language
features. Verify both the portable ZIP and the target-specific installed ZIP.
[Debugger architecture](architecture/vim-debugger.md) · [Vim package commands](../extensions/vim/README.md#development-and-verification)

## Monorepo command discipline

GNU Make is the documented public interface for normal repository operations.

Prefer:

```text
make prepare [extension ...]
make build [extension ...]
make test [extension ...]
make lint [extension ...]
make clean [extension ...]
make package <extension>
make package-check <extension>
make install vscode [TARGET=<target>]
make test-installed vscode [TARGET=<target>]
make release vscode <version|major|minor|patch|preid>
make release jetbrains <version|major|minor|patch|preid>
make proto-sync
make proto-generate vscode
make proto-check vscode
make proto-generate jetbrains
make proto-check jetbrains
```

Rules:

* Do not introduce a second repository-level command surface in root
  `package.json`, ad-hoc shell scripts, Gradle wrappers, npm scripts, or CI-only
  commands when the operation belongs in the monorepo interface.
* Editor-local build tools remain valid implementation details. The root Make
  interface should orchestrate them through `tools/editorium`.
* New integrations must plug into the integration catalog/adapter model. Adding
  an integration must not require copying orchestration logic across Makefile or
  workflow files.
* Keep public Make targets stable unless the task explicitly changes the
  repository interface.
* Prefer extending existing verbs over inventing editor-specific top-level
  targets.
* CI should use the same underlying integration tooling as local development
  wherever practical.
* Do not move repository orchestration back into JavaScript package scripts.

Command support is not identical across integrations:

* Unscoped `make test` runs the Go tooling tests before both integration suites;
  unscoped `make lint` checks Go formatting and vet before both integration
  linters. Selecting an integration runs only that integration's operation.
* `prepare`, `build`, `test`, `lint`, `clean`, `package`, `package-check`, and
  protobuf client generation/checking support both VS Code and JetBrains.
* `install`, `test-installed`, and target-matrix generation currently
  support VS Code. Vim supports `test-installed` against its portable and runtime ZIPs.
* Vim uses explicit `prepare`, `test`, `lint`, `clean`, `package`,
  `package-check`, and `test-installed` commands. `make prepare vim` stages
  the development bridge and pinned daemon for the current host. Unscoped commands continue to select the two
  production integrations.
* `make ci-matrix vscode` and the Go tool's `release-ci` commands are internal CI
  entrypoints. They must remain implementations behind Make/workflows, not a
  second contributor-facing command surface.

For cleanup, a scoped `make clean <extension>` removes that integration's
outputs. Unscoped `make clean` additionally removes `.dist/` and the managed
`shared/proto/ferretd/` schema cache. Neither form removes `node_modules` or
committed generated clients.

## Toolchains

Use repository-owned toolchain declarations rather than guessing versions:

* run Go tooling with the version declared by `tools/editorium/go.mod`;
* use `npm ci` and the scripts in `extensions/vscode/package.json`; its `engines`
  field is the VS Code compatibility contract, while workflows own the Node.js
  CI version; and
* use the checked-in JetBrains Gradle wrapper. `build.gradle.kts`,
  `settings.gradle.kts`, and the JetBrains workflow own the IntelliJ, Kotlin,
  Gradle-plugin, Java, and CI JDK versions.

For a fresh VS Code checkout, explicitly install its native tools with
`npm --prefix extensions/vscode ci`. This does not synchronize schemas,
download `ferretd`, or run preparation. The repository root has no npm metadata.
JetBrains setup and toolchain provisioning are described in its
[prerequisites](../extensions/jetbrains/README.md#prerequisites).
The independent Wire fixture has its own Go requirement in
`fixtures/wire-host/go.mod`; use that module's declaration for fixture builds.

## Integration boundaries

### VS Code

`extensions/vscode` owns Visual Studio Code-specific adaptation, including:

* extension activation and lifecycle;
* TextMate syntax fallback;
* VS Code language-client wiring;
* execution commands and editor UX;
* debug configuration and VS Code DAP adapter wiring;
* settings and configuration;
* generated TypeScript protocol clients;
* VSIX metadata and editor-specific packaging inputs;
* VS Code-specific tests.

The language client launches `ferretd lsp`; execution uses the generated daemon,
workspace, and execution gRPC clients; and each debug session launches its own
direct `ferretd dap` adapter process. Server-backed features require file-backed
Ferret documents. Untitled Ferret documents retain declarative TextMate support
but are not sent to daemon endpoints that require file URIs.

VS Code Debug captures the executable and selector at descriptor admission.
The unconfigured default starts DAP directly. Other launches use the same
generation, negotiated API, and provider checks as Run. The inline adapter
checks the configuration fingerprint before spawn and after initialize, gates
launch on adapter capability, and verifies the acknowledged runtime before
publishing a stop. Keep the reservation through process closure. Stop detaches
only that launch from shared discovery. Current-file Debug uses resource-scoped
Run settings. Explicit launch configurations own their parameters and runtime
directory.

VS Code packaging is target-specific. Each VSIX contains exactly one daemon for
one of `darwin-arm64`, `darwin-x64`, `linux-arm64`, `linux-x64`, `win32-arm64`,
or `win32-x64` and is written beneath `extensions/vscode/dist/`.

The VS Code extension must not independently implement semantic diagnostics,
completion, hover, navigation, Ferret formatting rules, breakpoint semantics,
stepping semantics, stack/variable semantics, or Ferret execution semantics when
those are provided by `ferretd`.

Treat editor metadata such as command IDs, configuration keys, language IDs,
debug types, context keys, publisher IDs, and package names as public
compatibility-sensitive contracts.

### JetBrains

`extensions/jetbrains` owns JetBrains Platform-specific adaptation, including:

* plugin metadata and compatibility;
* Kotlin implementation;
* Ferret file type and language registration;
* JVM host mapping and installed bundled-binary resolution;
* JetBrains native LSP provider and descriptor adaptation;
* native Run configuration, Run-console, execution, and cancellation adaptation;
* project-scoped authenticated execution-daemon connection lifecycle;
* separate compilation-workspace and runtime-working-directory resolution;
* generated Java protobuf and gRPC clients;
* native XDebugger presentation and per-launch LSP4J DAP session ownership;
* shared Run/Debug launch inputs, with protocol encoding kept in each adapter;
* frame-scoped inspection, expression evaluation, and native watches;
* project runtime configuration, generation-scoped discovery, and persisted runtime selection;
* Gradle configuration and plugin packaging;
* JetBrains-specific platform, binary-resolution, and integration tests.

JetBrains packages one universal ZIP containing `ferretd` for macOS, Linux, and
Windows on arm64 and x64. Production sandbox preparation acquires and copies
that complete matrix beside the plugin's `lib/` directory. Unit-test sandbox
preparation stays independent of artifact acquisition so tests can remain
offline. The JetBrains real-process suite builds the independent Go application
in `fixtures/wire-host`. JetBrains tests own its process, temporary runtime
configuration, and editor lifecycle assertions. Only fixture teardown or an
explicit host-loss test terminates the application.

Installed binary resolution remains passive and must not search `PATH` or add
fallback binaries. The JetBrains LSP descriptor constructs the `ferretd lsp`
command line and lets the JetBrains LSP subsystem own that process lifecycle.
Separately, the project-scoped execution connection owns lazy authenticated
`ferretd serve` startup, its channel, workspace cache, restart generation, and
shutdown. These LSP and execution processes must not be coupled.

Each Debug launch separately owns its `ferretd dap` process, LSP4J transport,
ordered state queue, breakpoint revisions, stop generations, and bounded cleanup.
The project debug launcher supplies coroutine lifetime only; it keeps no session
registry. XDebugger presentation must recheck generation and disposal on the UI
dispatcher. Initial synchronization failure aborts launch before configurationDone;
live synchronization failure ends only that session. Unverified breakpoint results
are nonfatal. Source edits do not replace an active debug session's compiled snapshot.
Inspection requests and presentation belong to one stop generation. Resume,
stepping, replacement stops, and disposal invalidate their handles and callbacks.
Ordinary inspection errors remain local to the node or evaluator; transport loss
ends the session. Values use upstream types, display text, optional immediate counts and child
references. Load DAP pages through native XDebugger callbacks. The daemon owns
range and continuation handles and supplies safe evaluation expressions.

Configured Debug launches use the fingerprint and absolute configuration path
captured across admitted generation startup. Verify the bytes before spawning
DAP and after initialize. A detected edit requires explicit Reload. Require the
adapter’s own runtime-selection capability for any configured file or explicit
selector. Validate its acknowledged name after initial breakpoint configuration
before exposing a stop. Keep the activity lease through owned-process cleanup,
including Stop during catalog preparation. Shared discovery belongs to the project.

For execution, the canonical project base is the compilation workspace when it
exists; otherwise the canonical source parent is used. The source must remain
inside that workspace. The working directory is a separate runtime filesystem
root. Omit a blank value, canonicalize native overrides on the plugin host,
and forward Wire overrides verbatim. Run resolves the selector and provider
using its admitted generation’s catalog and checks the returned session name.
Keep its activity lease through session acquisition and cleanup. Launcher
mechanics are isolated from generation and workspace-cache ownership.

Do not assume feature parity with VS Code. Implement only the capabilities
actually supported by the current JetBrains integration or required by the task.

When adding a capability already implemented in another editor, reuse the
protocol and behavioral contract, not the other editor's UI architecture.

### Shared inputs

`shared` is for editor-independent inputs, not generic application code.

Appropriate shared content includes protocol schemas and other immutable or
generated inputs that must be consumed consistently by multiple integrations.

`shared/proto/ferretd` is a synchronized, ignored schema cache. VS Code generates
and commits TypeScript clients from it; JetBrains generates and commits Java
protobuf/gRPC clients under `extensions/jetbrains/src/main/generated`.

Do not move editor API wrappers, lifecycle code, UI models, or convenience
helpers into `shared` merely to reduce duplication. Similar-looking editor code
often has different lifecycle and ownership rules.

## ferretd and protocol synchronization

`ferretd.json` is the sole version pin for both bundled daemon distributions and
the corresponding daemon protocol schemas.

Rules:

* Do not add an editor-local `ferretd` version pin.
* Do not vendor a second unmanaged copy of the daemon schemas into an extension.
* `shared/proto/ferretd` is a synchronized cache, not an independent source of
  truth.
* Preserve atomic synchronization behavior: failed download, extraction,
  validation, or replacement must not corrupt a previously valid cache.
* Validate downloaded artifacts and schemas before consuming them.
* Shared acquisition uses the canonical six-target `ferretd` release model.
  Editor identifiers, JVM aliases, Go OS/architecture values, and release asset
  names are separate representations and require explicit mappings.
* Verified release artifacts are reused from
  `.dist/ferretd/<version>/<target>/`; checksum or content failures must evict
  corrupt cache entries rather than silently reusing or falling back from them.
* Generated clients belong to their extension and may be committed when the
  repository workflow requires it.
* Never hand-edit generated protocol clients.
* Change the source schema or generator inputs and regenerate.
* `proto-check` must detect drift between generated output and committed clients;
  both `make proto-check vscode` and `make proto-check jetbrains` are implemented.
* A daemon-version update is incomplete until protocol compatibility,
  generation, packaging, and relevant integration tests have been evaluated.

Do not change protobuf definitions in Editorium to compensate for a daemon API
problem. The protocol contract is owned by the daemon/API repository.

### Protocol compatibility and maintenance

The pin in `ferretd.json` determines the bundled daemon and matching schemas.
Both editors request API 1.1 for local execution and accept API major 1 with
minor 1 or later. Catalog-based runtime selection requires API 1.3 or later
within major 1. VS Code Wire Run and Debug require API 1.4 or later within
major 1. External applications must support Wire handshake revision `v2`
(Wire `v1.0.0-alpha.6`). Run uses acquisition cancellation when a Session
creation reply is lost. Each Debug integration checks its own adapter's
`supportsFerretRuntimeSelection` capability for a configured runtime file
or explicit selector, including `local`. See the
[VS Code](../extensions/vscode/README.md#runtime-catalog) and
[JetBrains](../extensions/jetbrains/README.md#project-runtimes) guides for
editor-specific compatibility and behavior.

The managed schema cache includes its ignored `.ferretd-version` marker.
`shared/proto/google/rpc/status.proto` is a separately owned, committed
third-party input. Normal synchronization is a no-op when the marker and
required schemas match the pin. Forced synchronization atomically replaces
the managed tree; failures preserve the prior valid cache. Client checking
generates into a temporary tree and reports drift without rewriting the checkout.

To update the daemon:

1. Change the sole version in `ferretd.json`.
2. Run `make proto-sync FORCE=1`.
3. Run `make proto-generate vscode` and `make proto-generate jetbrains`.
   Review both generated diffs and run `make proto-check vscode` and
   `make proto-check jetbrains`.
4. Run `make lint`, `make test`, `make package vscode`, and
   `make package jetbrains`, plus the applicable package checks and
   shared conformance cases.
5. Commit the pin, generated clients, and compatibility changes only; do not
   commit downloaded schemas, caches, staged binaries, or packages.

## Generated files

Generated files are derived output.

Never hand-edit:

* generated protobuf/gRPC clients;
* bundled or compiled extension outputs;
* packaged VSIX/ZIP artifacts;
* synchronized daemon schema caches;
* other files explicitly marked as generated.

Current generated/untracked boundaries include `.dist/`,
`shared/proto/ferretd/`, `extensions/vscode/bin/`,
`extensions/vscode/dist/`, `extensions/vscode/out/`, and JetBrains Gradle
`build/` output, including staged daemon binaries and plugin ZIPs. Generated VS
Code and JetBrains protocol clients are the exceptions: they are
integration-owned committed artifacts and must be changed only through their
supported generators.

Edit the owning source and use the repository-supported generator or build
command.

After generation:

* inspect the generated diff;
* ensure only expected files changed;
* verify generation is deterministic where the repository requires it;
* run the corresponding check target when one exists.

Do not commit local build outputs, staged daemon binaries, dependency caches, or
distribution artifacts unless the repository explicitly tracks them.

## Code and file organization

These rules are mandatory unless the task explicitly requires otherwise.

### General

* Organize files around clear responsibilities.
* Avoid `helpers`, `utils`, `common`, `misc`, and similarly vague dumping-ground
  modules.
* Prefer domain-specific names that make ownership obvious.
* Keep platform-specific code inside its integration.
* Do not mix unrelated lifecycle, protocol, packaging, UI, and configuration
  responsibilities in one file.
* Do not create abstractions solely because two pieces of code currently look
  similar.
* Prefer the smallest local change that fully solves the task.
* Do not perform opportunistic refactors unrelated to the requested change.

### One behavioral type per file

For TypeScript classes, Kotlin classes/objects, and Go structs with methods:

* Prefer one primary behavioral type per file.
* Keep that type's methods in the same file.
* Do not place multiple unrelated method-bearing types in one file.
* Small passive data-only types may remain together when they form one narrow
  model and have no behavior.
* Interfaces and data types that define one cohesive contract may be grouped in
  a contract/model file when that is clearer than artificial fragmentation.

### Methods and regular functions

A file centered on a class, object, or struct with methods must not also contain
unrelated top-level/package-level functions.

Top-level/package-level functions may coexist with a behavioral type only when
they are constructors/factories for that type or unavoidable platform entry
points required by the framework.

If a function conceptually belongs to a type's state, invariants, lifecycle, or
resources, make it a method.

If it is genuinely stateless package/module behavior, place it in a
responsibility-focused file rather than beside unrelated methods.

Do not keep a regular function next to methods merely because those methods are
its only callers.

## TypeScript and VS Code conventions

* Keep extension activation thin. Activation should compose services and
  register editor integrations rather than accumulate business logic.
* Prefer explicit lifecycle ownership for disposables, processes, clients,
  channels, and cancellation resources.
* Anything registered with VS Code must have a clear disposal path.
* Treat workspace, window, document, and extension-host lifecycle differences
  explicitly.
* Preserve remote-extension-host behavior. Do not accidentally assume the UI
  machine and extension host share a filesystem or executable environment.
* Do not assume every Ferret document has a file URI.
* Keep LSP transport/adaptation separate from user commands and presentation.
* Keep execution lifecycle separate from language-server lifecycle unless the
  daemon contract explicitly couples them.
* Keep debugger process lifecycle separate from long-lived language-server or
  execution-daemon lifecycle.
* Use generated protocol types instead of parallel handwritten wire models.
* Avoid `any` when the external or internal contract can be modeled precisely.
* Validate untrusted editor configuration and external process results at the
  boundary.
* Preserve command IDs and configuration keys unless an intentional migration is
  part of the task.
* Tests should exercise lifecycle and editor-facing behavior, not merely mock
  implementation details.

## Kotlin and JetBrains conventions

* Follow idiomatic Kotlin and IntelliJ Platform lifecycle patterns.
* Prefer services, listeners, extension points, and disposables appropriate to
  the JetBrains Platform rather than recreating VS Code architecture.
* Parent disposable resources correctly; do not leave listeners, processes, or
  project-scoped resources unowned.
* Keep UI-thread requirements explicit. Do not perform blocking daemon,
  filesystem, or network work on the UI thread.
* Keep project-scoped and application-scoped state separate.
* Treat plugin IDs, extension points, actions, settings keys, and compatibility
  ranges as compatibility-sensitive.
* Prefer immutable data models unless mutation is required by the platform
  lifecycle.
* Do not introduce Java merely for convenience when Kotlin already owns the
  integration.
* Avoid broad platform abstractions before multiple concrete usages justify
  them.
* Tests should verify JetBrains-specific contracts and lifecycle, not assume
  VS Code behavior.

## Go tooling conventions

`tools/editorium` is repository infrastructure, not an editor implementation.

Rules:

* Keep the Go tool generic across integrations.
* Integration-specific behavior belongs behind integration adapters/catalog
  entries.
* Do not spread `switch extensionName` or `if name == "vscode"` logic through
  unrelated packages. Centralize integration dispatch.
* Separate acquisition, validation, packaging, release, and command concerns.
* Treat filesystem mutation and archive extraction as security-sensitive.
* Validate paths before writing or extracting.
* Preserve atomic replacement where a failed operation could otherwise destroy a
  valid cache or staged artifact.
* Verify checksums for downloaded release artifacts.
* Do not silently fall back to a different daemon version or executable.
* Keep errors actionable and preserve underlying causes with idiomatic wrapping.
* Thread `context.Context` through operations that may block, spawn processes, or
  perform network/filesystem work when cancellation is meaningful.
* Avoid hidden global mutable state.
* Prefer deterministic ordering for catalogs, matrices, package contents, and
  generated output.
* Keep canonical release targets editor-neutral. VS Code target IDs and JVM/Go
  platform or architecture names must be adapted explicitly rather than treated
  as interchangeable.
* Treat shared acquisition, protocol, and release tooling as shared CI-owned
  infrastructure. Workflow path filters may exclude clearly editor-owned
  adapters, but must not classify mixed/shared tooling by only its current
  callers.

### Go file structure

For Go code in `tools/editorium`:

* Keep one struct with methods per file.
* Do not mix methods with ordinary package-level functions unless those
  functions are constructors for the file's struct.
* Move stateless package behavior to a responsibility-focused file.
* Do not create generic `helpers.go` or `utils.go`.
* Group related passive package-level types when they form one narrow contract;
  do not scatter tiny data types unnecessarily.
* Keep constructors and methods adjacent to the type they own.

## Process and resource lifecycle

Editor integrations spawn or own long-lived resources. Lifecycle behavior is a
correctness concern.

For processes, language clients, daemon connections, debug adapters, output
channels, listeners, and editor registrations:

* identify the owner;
* identify when the resource starts;
* identify when it must stop;
* make cancellation explicit;
* make repeated shutdown safe when practical;
* avoid leaking child processes after extension/plugin shutdown;
* avoid leaving stale workspace/project registrations;
* handle editor restart, reload, workspace/project close, and configuration
  changes deliberately.

Do not restart unrelated services when one configuration surface changes.

If a change intentionally invalidates active work, document and test that
behavior.

## Filesystem and remote-host behavior

Editor code must not assume all execution is local to the user's desktop.

In VS Code, Remote SSH, Dev Containers, WSL, Codespaces, and similar modes can
run the extension on a different host from the UI.

Rules:

* Resolve and execute bundled binaries on the extension/plugin host.
* Use editor APIs for workspace/document identity rather than reconstructing
  paths from display strings.
* Distinguish file URIs from untitled or virtual documents.
* Do not send a non-file document to a daemon endpoint that requires a filesystem
  path unless the protocol explicitly supports it.
* Normalize and validate external paths at process or packaging boundaries.
* Do not silently substitute another path when an explicit configured daemon
  path is invalid.

## Packaging and release discipline

Distribution logic is production code.

For packaging changes:

* preserve deterministic package contents;
* preserve the integration's distribution contract: one target-matched daemon
  per VSIX and the complete six-target daemon matrix in the universal JetBrains
  ZIP;
* validate manifest/plugin version against the intended release;
* validate target architecture/platform metadata;
* validate bundled daemon bytes/checksum where supported;
* validate executable mode on Unix targets;
* reject unsafe archive paths and malformed downloads;
* do not package local caches or unrelated build outputs.

VS Code release preparation resolves the requested version, updates the package
manifest and root lockfile versions, and validates a clean, synchronized `main`
checkout and the selected native/`TARGET` package. It commits changed manifests,
creates an annotated `vscode/v<semver>` tag, and atomically pushes `main` plus
the tag. Check-only mode qualifies the proposed version and restores manifests
without creating release refs. The tag-triggered release
workflow reuses VS Code validation to build and verify the complete six-target
set, creates the GitHub Release, and publishes only exact stable
`major.minor.patch` versions to the Marketplace; prereleases remain GitHub
Release artifacts. Marketplace publication uses GitHub Actions OIDC through
`vscode-marketplace`. Manual recovery runs from `main` and verifies the
original GitHub Release assets before publishing.

JetBrains releases use `pluginVersion` in `extensions/jetbrains/gradle.properties`
and annotated `jetbrains/v<semver>` tags. Local release tests and all three CI
test jobs require `FERRET_TEST_PASSIVE_HOST_LOSS=1` in the test JVM. The tagged
build embeds its commit. Verify the descriptor in the packaged JAR, all six
daemon payloads, author signature, size, and SHA-256 before publication.
Compare the packaged runtime libraries with Gradle’s production inputs and
check dependencies by SHA-256. Compare daemon bytes directly with the verified cache.
The protected `jetbrains-marketplace` environment signs the qualified ZIP in a
read-only job. Remote tag object and peeled commit must match qualification at
signing, GitHub publication and Marketplace upload. GitHub write access belongs
to draft inspection and publication.
Recovery uses the original GitHub release assets. Marketplace updates require
manual first-listing bootstrap and an exact stable plugin version. Keep the
packaged IDE smoke status in the integration's validation record.

For VS Code release changes:

* keep release version syntax consistent with repository conventions;
* preserve the canonical integration/version tag scheme;
* validate before tagging or publishing;
* never publish or push a release from tests;
* keep credentials out of repository files and generated artifacts;
* prefer identity/federated publishing mechanisms supported by the target
  marketplace over long-lived embedded secrets;
* treat marketplace identifiers and publisher/plugin IDs as stable public
  identity.

Tagged release validation collects the full shared conformance profile for the
tagged commit and retains its report with native and package evidence.
Enforced editors require a successful aggregate before new publication. Local
release preflight covers the current qualified host and records the proposed
manifest identities. The Linux installed VSIX smoke records the tested
archive's SHA-256, and the new-release workflow checks that digest against the
publication asset. Marketplace recovery continues to use the original assets.

Changes to publishing workflows require reviewing both local package validation
and remote marketplace assumptions.

## Tests and validation

Editorium validation runs each affected integration's native and required
shared conformance suites separately on Linux, macOS, and Windows. The Go
planner selects affected integrations, scenario scope, and expected results.
Versioned runners and disabled matrix fail-fast preserve sibling evidence.
Shared conformance is in observation for both editors. The native suites emit
named results for the two accepted coverage gaps. Use the [admission procedure](architecture/conformance-testing.md#approval-and-rollout)
for focused Linux verification, full hosted dispatch and candidate replay.
CI must also build, lint, package, and verify each extension's
distributable. Each integration owns the additional checks for its editor and
package format.

Add or update tests for every behavior change.

Test at the layer that owns the contract:

* generic orchestration belongs in `tools/editorium` tests;
* VS Code lifecycle and commands belong in VS Code tests;
* JetBrains platform behavior belongs in JetBrains tests;
* generated-client drift belongs in protocol checks;
* package contents belong in package validation;
* daemon integration behavior belongs in explicit integration tests;
* release workflow logic should be validated without actually publishing.

Run the narrowest relevant command first, then broaden in proportion to risk.

Examples:

```text
make test vscode
make lint vscode

make test jetbrains
make lint jetbrains

make proto-check vscode
make package vscode TARGET=<target>
make package-check vscode TARGET=<target>

make package jetbrains
make package-check jetbrains

make test
make lint
```

Use the current `Makefile`, manifests, Gradle files, and workflows to determine
the exact supported commands.

Do not claim that tests, lint, generation, package validation, or publishing
checks passed unless they actually ran successfully.

Report unavailable tooling or environment limitations explicitly.

## Cross-editor behavior changes

When implementing the same Ferret capability in more than one editor:

1. identify the daemon/protocol contract first;
2. preserve the same language/runtime semantics;
3. adapt UX independently to each editor's conventions;
4. do not force identical internal architectures;
5. share protocol inputs, not editor lifecycle code;
6. test each editor at its own integration boundary.

A capability implemented in one editor does not automatically belong in all
others. Do not expand task scope to create parity unless requested.

## Engineering discipline

For every non-trivial change:

1. Identify the owning integration or repository subsystem.
2. Identify the external contract and current behavior being preserved or
   intentionally changed.
3. Verify whether behavior belongs in Editorium or upstream in
   Ferret/`ferretd`.
4. Choose the smallest implementation that fits the current architecture.
5. Add or update correctness tests.
6. Run the narrowest relevant validation.
7. Broaden validation according to cross-editor, packaging, protocol, or release
   risk.
8. Evaluate documentation impact.
9. Review the complete final diff using the [review checklist](../REVIEW.md).
10. Fix actual findings and rerun affected validation.
11. Report behavior, validation, documentation, review results, and limitations
    accurately.

A task is not complete merely because the first implementation compiles or its
tests pass.

Do not introduce speculative abstractions, package moves, framework migrations,
or editor parity work unrelated to the requested change.

## Documentation synchronization

Documentation is part of the change.

Before completing every non-trivial task, evaluate whether the implementation
changes any documented:

* feature or editor capability;
* command or workflow;
* setting;
* extension/plugin behavior;
* daemon requirement;
* protocol workflow;
* packaging or release process;
* supported platform or target;
* architecture or subsystem responsibility.

Update the relevant repository or integration-local documentation in the same
task.

Do not update documentation mechanically when behavior or guidance did not
change.

If a change affects public Ferret documentation maintained in another
repository, identify the exact required follow-up in the final report when that
repository is unavailable.

## Change and reporting discipline

Prefer an existing local pattern over a new architectural pattern.

Leave already-correct code alone.

If requested work exposes a necessary supporting cleanup, keep it narrow and
explain why it is required.

The final report for a non-trivial change must state:

* owning subsystem/integration and files changed;
* behavior and invariants preserved or intentionally changed;
* tests added or updated;
* generation/package checks performed when applicable;
* validation commands actually run;
* documentation updated, or documentation impact evaluated as none;
* completion of [the review checklist](../REVIEW.md);
* material findings corrected during review;
* remaining limitations or skipped validation.

Do not claim success for anything that was not actually validated.

## Response style

Keep responses practical and easy to scan.

Use short sections, focused bullets, and code blocks only for code, commands, or
configuration. Explain why a change is needed before how it works. Summarize each
changed file's responsibility and avoid repeating the same context.
