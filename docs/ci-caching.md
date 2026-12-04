# CI dependency caches

Editorium validation selects affected editors in Go on pull requests and pushes to `main`. Draft
pull requests get the same checks. Reusable release qualification runs the
existing tests, packaging, and artifact checks for the tagged revision.

## Cache contents and ownership

Designated default-branch jobs publish versioned caches only after acquiring
and verifying the dependency inputs. Pull requests, CodeQL, and tag workflows
restore caches and resolve missing dependencies locally. A successful restore
is evidence about the archived key. Gradle still probes each workload's inputs
offline before running the workload.

| Inputs | Cache identity | Writer |
| --- | --- | --- |
| npm content-addressed downloads | OS, architecture, Node major, npm lockfile | VS Code test or target package job on each platform |
| Go module proxy downloads and checksum data | OS, architecture, module manifests and sums, and selected tooling, fixture, and Vim bridge modules | JetBrains test or VS Code package job for existing scopes. Each Vim platform test job writes its bridge-specific key. |
| Gradle wrapper ZIP | Distribution URL and pinned SHA-256, shared across platforms | Dependency warmer |
| Gradle module artifacts and resolution metadata | Schema, OS, architecture, Gradle version, and dependency fingerprint | Dependency warmer |
| Primary IntelliJ SDK installer | Schema, OS, architecture, and product version and build | Dependency warmer, subject to budget |
| ferretd release archives and checksums | `ferretd.json` | JetBrains package job |
| VS Code test archives | Platform and Microsoft SHA-256 | VS Code test or Linux x64 installed smoke job |

Gradle module restores try the exact fingerprint first, then the most recent
compatible key for the same schema, OS, architecture, and Gradle version.
The fingerprint covers the JDK feature version, Gradle settings, dependency
declarations, wrapper inputs, and any version catalogs, locks, or dependency
verification metadata.
The SDK and wrapper use exact keys. CI checks the original wrapper archive's
SHA-256 before staging it, and the wrapper checks the ZIP again when it
installs into a fresh Gradle home.

Gradle preparation resolves actual artifacts, including the compiler, test
classpath, and the pinned Verifier CLI and signing tools. A cache probe that
needs online resolution must pass again offline before the warmer saves.
Compilation, tests, and package execution take place after acquisition.
The Linux packaging job acquires the Verifier-only IDEs separately and
reuses the primary SDK for its matching entry. The complete matrix runs
offline after acquisition. The additional installers and all extracted IDEs
stay in the job. Persistent snapshots hold dependency inputs and filtered
resolution metadata. Build outputs, transforms, lock files, IDE sandboxes,
and credentials stay on the runner.

The acquisition steps retry only recognized temporary transport failures and
HTTP 429, 502, 503, or 504. The retry policy allows three attempts, exponential
backoff with jitter, and up to 60 seconds of total retry delay per phase. It
honors exposed `Retry-After` values that fit the remaining budget. GitHub job
summaries record resolution, retries, and publishing outcomes even when a
later build or test fails.

Ferretd archives are checked and extracted on every use. Release qualification
downloads the official checksum manifest before package or test acquisition.
The VS Code tests use the verified version in
`extensions/vscode/test/vscode-distributions.json`. Update its commit and three
SHA-256 values together with the version using Microsoft's version metadata.
The installed smoke test resolves current stable again on every run and
verifies the archive against the current metadata. Unit, integration, and
installed smoke tests still start fresh editor profiles.

## Warm the caches

Gradle warming runs nightly and on dependency-related pushes to `main`.
Dispatch it on `main` to replenish missing entries without editor compilation
or conformance. The supported qualification hosts supply the runner matrix.
One warmer runs at a time, and SDK writes are serialized so each budget check
can account for the preceding write.

```sh
gh workflow run warm-dependencies.yml --ref main
```

The Gradle key namespaces have a single writer restricted to the trusted
warmer on `refs/heads/main`. Checkout follows the triggering commit. Tag
workflows can restore default-branch entries and verify their own dependency
requirements. Recovery for tags that predate dependency preparation uses the
checked-out tag's signing path. GitHub scopes any PR-created cache to the PR merge ref so
base-branch and release builds cannot consume it. Fallback searches respect
the same scope and Gradle's compatible prefix. Anyone who can run a PR can
potentially read a default-branch cache, so snapshots must contain only
publishable dependency inputs.

Gradle cache entries are immutable. An incomplete exact hit can be repaired
for the running job. Identify its exact key and ref before removing that
entry and rerunning the warmer. Retire superseded SDK and old-schema entries
if usage approaches 8 GB, keeping active keys and the most recent useful
module fallback per platform. If an SDK would exceed the budget or GitHub's
usage is unavailable, the warmer skips that SDK save and logs the decision.
Continue to warm npm, Go, ferretd, and VS Code archive inputs through their
designated validation jobs on `main`.

## CodeQL cutover

1. With default setup active and `EDITORIUM_CODEQL_UPLOAD` unset, verify the
   candidate's four SARIF artifacts and Java and Kotlin extraction against the
   existing main and PR analyses. The candidate retains the current categories,
   extended queries, remote threat model, and weekly coverage.
2. A repository administrator disables default setup and sets the Actions
   repository variable `EDITORIUM_CODEQL_UPLOAD` to `true`. Dispatch
   `codeql.yml` on `main`. Verify all four accepted analyses in code scanning
   and one pull request scan.
3. If the upload or coverage checks fail, unset the variable and restore
   default setup. Leave historical analyses in place.

## Measurement

The December 1, 2026 pre-change snapshot had 14 entries totaling 9.55 GB.
CodeQL used 6.92 GB, Gradle used 1.54 GB, Go used 0.71 GB, and npm used
0.39 GB. Gradle transforms accounted for about 1.54 GB. Two Java CodeQL
entries accounted for about 6.87 GB.

Before the new warmer was deployed, the December 3 snapshot had 22 entries
totaling 11.88 GB. Legacy CodeQL entries accounted for 6.92 GB and the two
v1 Gradle entries for 3.44 GB. The warmer can publish the new module and wrapper
keys while the old namespaces age out. SDK publication requires enough space
under the budget, so review those superseded entries before measuring
fully warm SDK restores.

| Pre-change sample | Restore hit rate | Workflow duration |
| --- | --- | --- |
| [JetBrains, 46560109456](https://github.com/MontFerret/editorium/actions/runs/46560109456) | Gradle 0/4 | 13m 49s |
| [VS Code, 46560109450](https://github.com/MontFerret/editorium/actions/runs/46560109450) | npm 1/4 across the editor jobs and Linux x64 package | 11m 01s |

Local macOS arm64 checks illustrate reuse before the trusted GitHub caches
are seeded. These measurements exclude GitHub cache transfer time.

| Local check | Inputs | Cold | Warm |
| --- | --- | ---: | ---: |
| VS Code archive staging | 135,066,330 bytes | 3.95s | 1.09s |
| npm install with audit | 132 MiB of download data | 49.94s | 4.36s |
| Go module prefetch | 23 MiB of download data | 6.44s | 2.13s with the proxy disabled |
| Clean Gradle compile | 1.72 GB with Zstandard compression | — | 2m 19s offline from the restored module snapshot |

With the split snapshots on macOS arm64, the original wrapper ZIP measured
151 MB, module files and metadata measured 241 MB, and the primary SDK
installer measured 1.51 GB before GitHub archive compression. The wrapper ZIP
took 16 seconds to acquire and under one second to verify and stage from disk.
Gradle prepared a fresh home from the copied snapshots in 56 seconds and
recompiled Java and Kotlin offline in 37 seconds.

Record the first cold and warm runs under the new keys and their revision,
runner, acquisition and qualification durations, download counts, retries,
and total elapsed time. Count exact hits, fallback hits, and misses. Compare a
source-only change and a dependency-pin change against those keys. A warm
CodeQL job should show offline preparation, zero Gradle downloads, and fresh
Java and Kotlin compilation after tracing begins. Record compressed bytes by key and ref with
`gh cache list --limit 100 --json ref,key,sizeInBytes,lastAccessedAt`, and get
the total from `gh api repos/MontFerret/editorium/actions/cache/usage`.

Check the aggregate across all platforms and retained fallback generations
against the 8 GB target. Recheck after the inactivity window to distinguish
superseded entries from steady-state use. Record any ongoing failures or
large fetches from the Linux Verifier IDE acquisition before evaluating a
separate cache for those distributions.

The conformance summary records Gradle restore state and whether preparation
needed upstream access, alongside existing cache and worker timings. CI uses
explicit saves immediately after acquisition and confirms availability using
an exact lookup.
The worker reuses the staged editor, verifies and acquires its daemon once,
and builds one Wire fixture binary if a selected scenario needs it. Report
case initialization, execution, and cleanup separately from worker setup.
Use the same candidate revision and runner labels for cold and warm samples.


JetBrains compiles the test classes once before opening a conformance case.
The single-use Gradle process uses the same 3 GiB heap, 1 GiB metaspace and
two-worker limit as CodeQL's traced build. This budget prevents the cold
Kotlin compilation failure observed with Gradle's default 512 MiB heap.
Each case still launches an isolated IDE sandbox.


Conformance fixture files use LF in every checkout. The Wire evidence matcher
normalizes only the Windows drive letter for a source filename. VS Code reads
virtualized debugger rows through the native Variables tree and normalizes
newline spelling in output snapshots before checking that their history is
unchanged.
