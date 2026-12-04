# AGENTS.md

Editorium owns editor integration and UX. Ferret and ferretd own language,
formatting, execution, and debugger semantics. Keep editor-specific lifecycle
in its integration. Shared tooling owns repository orchestration.

- Use the root `Makefile` and `tools/editorium`. `ferretd.json` pins the bundled
  daemon and matching protocol inputs. `shared/proto` owns shared schemas, and
  each integration owns its generated clients.
- Start with [repository development](docs/development.md) for ownership and
  lifecycle. Follow the relevant conventions for
  [VS Code](docs/development.md#typescript-and-vs-code-conventions),
  [JetBrains](docs/development.md#kotlin-and-jetbrains-conventions), or
  [Go tooling](docs/development.md#go-tooling-conventions).
- Use [local verification](docs/development.md#verification) for scope and
  [shared conformance](docs/architecture/conformance-testing.md#running-the-shared-cases)
  for case selection, native drivers, and result artifacts.
- Add or update a shared scenario for each new common capability or regression
  whenever the behavior is reliably observable. Cover editor-specific behavior
  in the native suite.
- Make CI failures actionable without downloading artifacts. Publish diagnostics
  in the workflow log and use job summaries and annotations to surface the
  relevant findings. Retain artifacts for detailed evidence and replay.
- Review the complete change using [REVIEW.md](REVIEW.md).

Use integration manifests, Gradle settings, and CI for supported versions and
platforms. Preserve editor and daemon process ownership, generated-source
boundaries, and stable command, setting, and package identities.
