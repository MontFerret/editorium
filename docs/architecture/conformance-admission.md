# Conformance enforcement admission

## Admission decision

JetBrains and VS Code are in observation. The runs below record qualification of `c07569e4a1bc29aac47cadfe7697722f99a102af` for the pinned daemon, editor builds and six hosts. Promotion requires admission evidence on the final candidate and explicit maintainer approval. [Qualified commit](https://github.com/MontFerret/editorium/commit/c07569e4a1bc29aac47cadfe7697722f99a102af)

Both first-attempt workflows qualified independently. Strict replay from the candidate checkout used each run’s own plan, original worker directories, native reports and hosted `jobs.jsonl`. The replay matched the hosted matrix, native evidence, worker status and verdict in each run. Every corresponding pair of worker archives had distinct GitHub artifact IDs and digests. All six VSIX distribution jobs and the JetBrains build, verification and packaging job passed in both workflows.

| Workflow | Shared passed | Native gap tests passed | Cleanup entries closed | Elapsed | Sum of job times | Conformance artifacts |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| [Full admission 47234803822](https://github.com/MontFerret/editorium/actions/runs/47234803822) · [report](https://github.com/MontFerret/editorium/actions/runs/47234803822/artifacts/15792511784) | 246 | 12 | 1,056 | 70m 49s | 183m 28s | 8.2 MiB |
| [Full admission 47243675459](https://github.com/MontFerret/editorium/actions/runs/47243675459) · [report](https://github.com/MontFerret/editorium/actions/runs/47243675459/artifacts/15803331118) | 246 | 12 | 1,056 | 64m 03s | 166m 27s | 8.2 MiB |
| [JetBrains release rehearsal 47235700267](https://github.com/MontFerret/editorium/actions/runs/47235700267) · [report](https://github.com/MontFerret/editorium/actions/runs/47235700267/artifacts/15793625369) | 123 | 6 | 528 | 65m 58s | 115m 38s | 6.2 MiB |
| [VS Code release rehearsal 47243693419](https://github.com/MontFerret/editorium/actions/runs/47243693419) · [report](https://github.com/MontFerret/editorium/actions/runs/47243693419/artifacts/15799410969) | 123 | 6 | 528 | 67m 01s | 43m 45s | 1.8 MiB |

The elapsed interval includes queueing. Job times sum the start-to-finish intervals of completed, non-skipped GitHub Actions jobs, which run in parallel. Artifact sizes are compressed totals for the plan, workers and aggregate. Across the two full admissions, recorded worker setup took 18–38 seconds for VS Code and 90–152 seconds for JetBrains. GitHub billing and peak memory were outside these measurements.

### Six-host admission matrix

Each linked worker archive contains its original shared results and Mocha JSON or Gradle JUnit XML. Counts apply independently to each full admission.

| Editor and host | Shared | Named native | Cleanup | First worker | Second worker |
| --- | ---: | ---: | ---: | --- | --- |
| JetBrains · macOS arm64 | 41/41 | 2/2 | 176/176 | [Evidence](https://github.com/MontFerret/editorium/actions/runs/47234803822/artifacts/15790057805) | [Evidence](https://github.com/MontFerret/editorium/actions/runs/47243675459/artifacts/15800390219) |
| JetBrains · Linux amd64 | 41/41 | 2/2 | 176/176 | [Evidence](https://github.com/MontFerret/editorium/actions/runs/47234803822/artifacts/15788714386) | [Evidence](https://github.com/MontFerret/editorium/actions/runs/47243675459/artifacts/15798025358) |
| JetBrains · Windows amd64 | 41/41 | 2/2 | 176/176 | [Evidence](https://github.com/MontFerret/editorium/actions/runs/47234803822/artifacts/15791221594) | [Evidence](https://github.com/MontFerret/editorium/actions/runs/47243675459/artifacts/15801855507) |
| VS Code · macOS arm64 | 41/41 | 2/2 | 176/176 | [Evidence](https://github.com/MontFerret/editorium/actions/runs/47234803822/artifacts/15788998860) | [Evidence](https://github.com/MontFerret/editorium/actions/runs/47243675459/artifacts/15794762208) |
| VS Code · Linux amd64 | 41/41 | 2/2 | 176/176 | [Evidence](https://github.com/MontFerret/editorium/actions/runs/47234803822/artifacts/15788534325) | [Evidence](https://github.com/MontFerret/editorium/actions/runs/47243675459/artifacts/15793169516) |
| VS Code · Windows amd64 | 41/41 | 2/2 | 176/176 | [Evidence](https://github.com/MontFerret/editorium/actions/runs/47234803822/artifacts/15787879556) | [Evidence](https://github.com/MontFerret/editorium/actions/runs/47243675459/artifacts/15793778385) |

The reporter verified both accepted gaps against the original native report hashes, run, candidate, editor build, protocol and daemon digest on each platform. The native suites passed with their declared platform skips. Signature help and document symbols remain optional inventory items. [Test suites and retirement conditions](../../tools/editorium/conformance_catalog.go)

| Shared coverage gap | VS Code Mocha test | JetBrains JUnit test |
| --- | --- | --- |
| `runtime.retry` | `reports discovery failures to Run and preserves live replacement on retry` | `FerretdRuntimeDiscoveryTest.failedReplacementDiscoveryRetriesOnTheSameDaemonAndUnblocksLaunchOnlyOnSuccess` |
| `debugger.cancel-inspection` | `preserves inspection capabilities, page identities, virtual metadata and targeted cancellation` | `FerretCollectionInspectionIntegrationTest.cancellingHeldAndQueuedPagesSkipsTheirWireReads` |

The VS Code release rehearsal produced six VSIX packages. Local release checks verified the assets and matched the installed Linux x64 receipt to the SHA-256 of that run’s package. The two admissions also matched their own installed receipts to their own VSIX files. The JetBrains rehearsal passed Plugin Verifier, package-content inspection and signing with disposable credentials. These were read-only validation dispatches. [JetBrains package job](https://github.com/MontFerret/editorium/actions/runs/47235700267/job/144714111567)

### Unsuccessful candidate runs

During the GitHub Actions incident, one full admission passed all 246 shared cells, all 12 native gap tests, all 1,056 resource closures and packaging. The aggregate received HTTP 502 fetching the workflow attempt’s job list. Its original `jobs.jsonl` was empty. The admission workflow and strict replay both failed. The first VS Code release rehearsal recorded the same failure with 123 shared passes and six native gap passes. Observation allowed its workflow to finish green while strict replay rejected it. Both original reports are retained. Subsequent dispatches collected fresh results at the same revision. [Failed admission](https://github.com/MontFerret/editorium/actions/runs/47234785111/artifacts/15793615180) · [First VS Code rehearsal report](https://github.com/MontFerret/editorium/actions/runs/47235414694/artifacts/15792220320) · [GitHub incident](https://stspg.io/ty2lj8g7ps5q)

## Task 7.1 baseline

Both editors were in observation at the merged baseline `9bb79a20a4449fc7d0cae20cf7d3ddf7447dabe5`. Three first-attempt admission dispatches at `0c7feea16c7b8632343ba67c8efa98c1c11db2b0` produced zero complete clean workflows. All twelve named native gap tests passed on each run. [Task 7 implementation and qualification](https://github.com/MontFerret/editorium/pull/47)

| Admission | Shared passes | Finding |
| --- | ---: | --- |
| [First](https://github.com/MontFerret/editorium/actions/runs/47202281393) | 246/246 | GitHub could not assign the macOS arm64 VSIX packaging job a runner. |
| [Second](https://github.com/MontFerret/editorium/actions/runs/47202304530) | 245/246 | The JetBrains macOS driver observed two highlights for one diagnostic. Maven Central also returned HTTP 429 during Plugin Verifier setup. |
| [Third](https://github.com/MontFerret/editorium/actions/runs/47204296794) | 245/246 | The JetBrains Linux driver independently observed the duplicate highlight. |

The macOS and Linux traces show one version-zero syntax diagnostic at UTF-16 columns 7–8 on opening `invalid.fql`. Both attempts closed the editor harness, bridge and temporary environment. The file-recognition and language-lifecycle controls passed on all six workers. The later PR validation again recorded the macOS diagnostics failure while observation allowed the workflow to pass. [macOS worker](https://github.com/MontFerret/editorium/actions/runs/47202304530/artifacts/15774889585) · [Linux worker](https://github.com/MontFerret/editorium/actions/runs/47204296794/artifacts/15776906219) · [PR observation](https://github.com/MontFerret/editorium/actions/runs/47220142352)

The subsequent merged baseline run passed its observation gate with 245 of 246 shared cells and all 12 named native results. JetBrains Linux repeated the duplicate diagnostic. Its hosted aggregate also received no job conclusions from the Actions jobs endpoint and marked every worker blocked. The qualification verdict was false. [Merged baseline report](https://github.com/MontFerret/editorium/actions/runs/47229430159/artifacts/15789038032)

## Diagnostic stabilization

The JetBrains conformance driver ran a full highlighting pass to read diagnostics. That pass and the normal LSP refresh could both write the same publication to the open document. In a heavy fixture, the LSP markup group was initially unregistered. Waiting for the first error alone timed out. Registering the IDE's highlighting passes before opening the first file allowed the normal refresh to install the error.

On macOS arm64, the unchanged baseline passed once and five instrumented launches also passed. A controlled overlap on the pinned IDEA build then showed one client, one version-zero publication and two simultaneously valid error markers at columns 7–8. The first marker came from `LspHighlightingPass` and the second from `LspHighlightingApplier`. A later refresh removed one before that local scenario finished. The original hosted attempts sampled the duplicate and failed. The probe changed scheduling only and is absent from the candidate.

The driver now reads document markup and checks the actual warning and error entries against the publication, including their multiplicity. The native regression exercises two distinct markers at the same span and removal of both while IntelliJ forbids the test fixture from running another highlighting pass. The shared scenario covers replacement, clearing, UTF-16 range, sibling isolation and reopening.

Independent replay of Task 7's first admission (run `47202281393`) exposed two evidence defects. Replacing the initial error with an empty array in a copy of the Linux trace still gave a positive verdict. A separate check found that an edited JetBrains buffer could claim the preceding LSP publication version. The live case and reporter now check the same ordered observations. JetBrains receipts must advance on edits, stay consistent on an unchanged revision and can start a new sequence on reopen. Strict replay accepted all six original diagnostics traces and rejected each altered cell. The historical workflow still failed packaging.

## Targeted qualification and review

On macOS arm64, five independent launches of `make test jetbrains SUITE=conformance CASE=language.diagnostics` passed after the driver fix. All seven cases under `CASE=language` passed. VS Code passed the diagnostics control before and after the change. Both editors passed a fresh diagnostics launch at the frozen candidate. On hosted Linux, the first focused dispatch passed diagnostics, file recognition and language lifecycle. The workspace language server closed on project disposal. [Linux workflow](https://github.com/MontFerret/editorium/actions/runs/47233932631) · [Three original case receipts](https://github.com/MontFerret/editorium/actions/runs/47233932631/artifacts/15788905471)

The local JetBrains native run recorded 250 passing unit/platform tests, one declared skip, and 51 passing live integrations. The passive markup and project-close regressions each executed and passed. The Go suite and vet, JetBrains lint and Plugin Verifier, workflow lint and cache-action tests passed. The relevant entry points are `go -C tools/editorium test ./...`, `go -C tools/editorium vet ./...`, `make test jetbrains SUITE=native` and `make lint jetbrains`.

Independent review used the merged baseline's review policy. Reviewers exercised the historical six-worker evidence and corrupted copies of its Linux diagnostics trace. Strict replay rejected both the missing initial error and the stale JetBrains edit version. Resetting the analysis version on a fresh document handle still passed. The Go qualification tests checked plan generation before worker execution, missing and conflicting attempts, failed cleanup, source revisions and missing named native results. Reproduce these checks with `go -C tools/editorium test -count=1 ./internal/conformance`.

Eight isolated CLI planning and reporting checks exercised documentation-only, VS Code-only, JetBrains-only and shared changes with observation and enforcement settings. The respective plans contained zero, three, three and six workers. With results withheld, both settings returned the same qualification verdict. Observation allowed the workflow gate to pass, while enforcement blocked affected plans. The documentation-only gate succeeded in both modes, and a dirty checkout failed planning before producing a manifest.

## Maintainer promotion and rollback

1. Collect two successful first-attempt admission dispatches with distinct run IDs on the same final candidate SHA. From a clean checkout of that SHA, strictly replay each plan with its own six worker artifacts and hosted job conclusions. Check the complete workflow conclusions, including packages, and retain the read-only release rehearsals. Record the run links in the maintainer decision outside the candidate commit. Any change to the candidate SHA starts a new pair. The [qualification guide](conformance-testing.md#approval-and-rollout) gives the commands and the exact native evidence for the two accepted gaps.
2. After explicit maintainer approval, enable `Enforced` for both entries in the [integration catalog](../../tools/editorium/conformance_catalog.go). The existing worker and reporter commands read these flags for ordinary tests, PRs and tagged release validation. Keep the admission profile strict.
3. In the rules applying to `main`, require **plan** and **conformance-report / report** from the GitHub Actions app. Record the prior rules and keep the existing native, distribution and security checks. At admission, the active rules protected against deletion and non-fast-forward updates. The required status context list was empty. [Planner job](https://github.com/MontFerret/editorium/actions/runs/47220142352/job/144659911225) · [Aggregate job](https://github.com/MontFerret/editorium/actions/runs/47220142352/job/144688837390)
4. Keep the top-level [Editorium validation workflow](../../.github/workflows/editorium-validation.yml) subscribed to all PRs. Go filters the worker plan inside the workflow. A documentation-only plan can complete the aggregate with zero workers. An editor-only plan runs one integration and a shared change runs both. The report runs after selected workers finish, including failures. A failed plan skips the report and the required planner check blocks the merge. Verify both contexts on representative PRs before enabling the rule. If a merge queue is introduced, add and verify the corresponding merge-group trigger before requiring these checks on the queue.
5. On tagged releases, require the tag's editor-scoped release aggregate through the existing reusable validation dependency before signing or publication. Retain installed VSIX digest verification, JetBrains package and tag verification, and recovery from original release assets. Use validation workflow dispatches with `profile=release` to rehearse.

To roll back an approved promotion, restore the prior required-check settings and revert the catalog flags to observation. Keep native and package gates active, preserve the failed run and its artifacts, and record the affected SHA and the reason for rollback. A later promotion requires a fresh admission decision.
