# Reviewing changes

## Review the change

- Inspect the complete diff, including new and generated files. For docs-only
  changes, check links, anchors, command examples, and `git diff --check`.
- For behavior changes, inspect ownership, compatibility, failure paths, and the
  tests that exercise the touched contract. Fix material findings and rerun
  checks affected by the fix.
- Use a fresh independent review when compatibility, lifecycle, security, or
  unresolved uncertainty makes a change material. Use the trusted base's
  policy for that review. Carry forward unresolved findings and reassess the
  scope and evidence after about three unresolved review rounds.

## Checks by risk

- **Owner and customer-visible behavior.** Check editor-local UX and lifecycle,
  daemon protocol delegation, configuration precedence, source identity,
  remote behavior, and cancellation. Exercise the owning editor on the
  affected path.
- **Shared behavior.** Use the [conformance guide](docs/architecture/conformance-testing.md)
  when a contract spans native drivers. Check case selection, expected
  observations, process exit, and fixture cleanup.
- **Protocol and packaging.** Verify the daemon pin, generated clients,
  package contents, target platform, and supported native/installed
  evidence. Keep shared tooling and editor-local implementation separate.

## Report evidence

Record the candidate revision, review policy revision when applicable, affected
contract, exact commands and environment, and the observed outcomes. Separate
passes, failures, empty selections, skips, blocked checks, and checks that did
not run. A successful package exit cannot prove that a named test ran. For
significant performance changes, include comparable baseline and candidate
measurements. Follow the [local verification guide](docs/development.md#verification).

## Detailed implementation checklist

After implementation and initial validation, review the complete resulting
change before considering any non-trivial task finished.

### Correctness and lifecycle

Verify the requested behavior is completely satisfied.

Look for:

* leaked processes, clients, listeners, subscriptions, or disposables;
* stale project/workspace registrations;
* cancellation races;
* shutdown/restart errors;
* platform-specific path mistakes;
* remote-host assumptions;
* invalid handling of untitled or virtual documents;
* incorrect daemon/version selection;
* lost underlying errors;
* incorrect configuration precedence;
* accidental fallback behavior;
* missing negative or boundary cases.

For bug fixes, prefer a regression test that fails without the fix.

### Architecture and ownership

Verify behavior remains in the correct layer.

Reject:

* Ferret semantic logic copied into an editor;
* DAP or LSP semantics recreated outside `ferretd`;
* editor-specific behavior leaking into generic tooling without an adapter;
* a second daemon version pin;
* unmanaged schema copies;
* cross-editor shared code that actually contains editor lifecycle assumptions;
* unnecessary public extension points;
* duplicated packaging/release logic.

### Clarity and organization

Look for:

* oversized activation/entry-point files;
* unrelated responsibilities in one file;
* multiple behavioral types packed together;
* ordinary functions mixed into method-bearing files;
* vague helper modules;
* duplicated lifecycle logic;
* misleading names;
* dead branches;
* temporary debugging output;
* comments describing abandoned approaches.

Apply the [language-specific file organization rules](docs/development.md#code-and-file-organization).

### Tests, generation, and packages

Review whether tests cover meaningful positive, negative, lifecycle, error, and
cancellation behavior.

For generated or packaged output, verify:

* generated files came from the correct source;
* generated drift checks pass where required;
* package contents are exact;
* no local caches or unrelated binaries are included;
* target-specific package metadata is correct;
* daemon version/schema/package assumptions agree.

### Complete diff

Inspect the complete final diff, not only individual files.

Verify that:

* every changed line belongs to the request or a necessary supporting change;
* no unrelated refactor remains;
* no accidental public command, setting, command ID, plugin ID, or package ID
  change remains;
* generated files changed only because their source inputs changed;
* manifests and documentation match behavior;
* CI uses the intended repository interfaces;
* resource ownership remains clear;
* editor-specific and generic boundaries remain coherent;
* the final solution is the smallest complete implementation.

When review finds a correctness, lifecycle, architecture, ownership, packaging,
protocol, security, documentation, organization, or meaningful coverage problem,
fix it and rerun affected validation.

Minor optional style preferences do not justify churn.
