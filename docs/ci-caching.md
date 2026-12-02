# CI dependency caches

Editorium validation selects affected editors in Go on pull requests and pushes to `main`. Draft
pull requests get the same checks. Reusable release qualification runs the
existing tests, packaging, and artifact checks for the tagged revision.

## Cache contents and ownership

Designated default-branch validation jobs populate exact, versioned keys after the dependency inputs are acquired or verified. Gradle snapshots are saved after successful native tests.
Pull requests, CodeQL, and release qualification use restore-only operations.
On a miss, the job acquires dependencies from their declared upstreams.

| Inputs | Cache identity | Writer |
| --- | --- | --- |
| npm content-addressed downloads | OS, architecture, Node major, npm lockfile | VS Code test or target package job on each platform |
| Go module proxy downloads and checksum data | OS, architecture, tooling and fixture module manifests and sums | JetBrains test or VS Code target package job on each platform |
| Gradle module artifacts and resolution metadata | OS, architecture, wrapper, dependency declarations and test IDE version | JetBrains test on each platform |
| ferretd release archives and checksums | `ferretd.json` | JetBrains package job |
| VS Code test archives | Platform and Microsoft SHA-256 | VS Code test or Linux x64 installed smoke job |

The Gradle snapshot captures the dependencies used by the test jobs, including
the primary IntelliJ distribution. The package job still resolves the full
Plugin Verifier matrix. Transforms, build outputs, lock files, and IDE
sandboxes stay on the runner. The Gradle wrapper retains its pinned checksum.

Ferretd archives are checked and extracted on every use. Release qualification
downloads the official checksum manifest before package or test acquisition.
The VS Code tests use the verified version in
`extensions/vscode/test/vscode-distributions.json`. Update its commit and three
SHA-256 values together with the version using Microsoft's version metadata.
The installed smoke test resolves current stable again on every run and
verifies the archive against the current metadata. Unit, integration, and
installed smoke tests still start fresh editor profiles.

## Warm the caches

Run both validation workflows on `main`. The runs perform the normal
qualification and refresh cache entries used by later runs.

```sh
gh workflow run jetbrains-validation.yml --ref main
gh workflow run vscode-validation.yml --ref main
```

The first VS Code run can download ferretd itself while the JetBrains writer is
still qualifying. Run the second pass after both first runs succeed. If a
specific immutable cache entry repeatedly fails an integrity check, identify
its key and ref in Actions, remove that entry, and rerun the trusted writer.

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

Record the first cold and warm runs under the new keys and their revision,
runner, acquisition and qualification step durations, and total elapsed time.
Count exact hits against attempted restores for each cache family. Compare a
source-only change and a dependency-pin change against those keys. Record
compressed bytes by key and ref with
`gh cache list --limit 100 --json ref,key,sizeInBytes,lastAccessedAt`, and get
the total from `gh api repos/MontFerret/editorium/actions/cache/usage`.

Recheck after the default seven-day inactivity window to distinguish
superseded entries from steady-state use. The target is under 8 GB with the
active keys present. GitHub evicts least recently accessed entries when the
repository reaches its cache limit.


The conformance summary records exact cache hits and misses. The wrappers use explicit cache saves after acquisition or verification. A trusted runner showed that nested cache post steps lost their path input and saved nothing.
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
