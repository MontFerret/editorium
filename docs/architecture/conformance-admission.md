# Conformance enforcement admission

## Task 7.1 baseline

Both editors are in observation. The merged baseline is `9bb79a20a4449fc7d0cae20cf7d3ddf7447dabe5`. Three first-attempt admission dispatches at `0c7feea16c7b8632343ba67c8efa98c1c11db2b0` produced zero complete clean workflows. All twelve named native gap tests passed on each run. [Task 7 implementation and qualification](https://github.com/MontFerret/editorium/pull/47)

| Admission | Shared passes | Finding |
| --- | ---: | --- |
| [First](https://github.com/MontFerret/editorium/actions/runs/47202281393) | 246/246 | GitHub could not assign the macOS arm64 VSIX packaging job a runner. |
| [Second](https://github.com/MontFerret/editorium/actions/runs/47202304530) | 245/246 | The JetBrains macOS driver observed two highlights for one diagnostic. Maven Central also returned HTTP 429 during Plugin Verifier setup. |
| [Third](https://github.com/MontFerret/editorium/actions/runs/47204296794) | 245/246 | The JetBrains Linux driver independently observed the duplicate highlight. |

The macOS and Linux traces show one version-zero syntax diagnostic at UTF-16 columns 7–8 on opening `invalid.fql`. Both attempts closed the editor harness, bridge and temporary environment. The file-recognition and language-lifecycle controls passed on all six workers. The later PR validation again recorded the macOS diagnostics failure while observation allowed the workflow to pass. [macOS worker](https://github.com/MontFerret/editorium/actions/runs/47202304530/artifacts/15774889585) · [Linux worker](https://github.com/MontFerret/editorium/actions/runs/47204296794/artifacts/15776906219) · [PR observation](https://github.com/MontFerret/editorium/actions/runs/47220142352)

## Diagnostic stabilization

The JetBrains conformance driver ran a full highlighting pass to read diagnostics. That pass and the normal LSP refresh could both write the same publication to the open document. In a heavy fixture, the LSP markup group was initially unregistered. Waiting for the first error alone timed out. Registering the IDE's highlighting passes before opening the first file allowed the normal refresh to install the error.

On macOS arm64, the unchanged baseline passed once and five instrumented launches also passed. A controlled overlap on the pinned IDEA build then showed one client, one version-zero publication and two simultaneously valid error markers at columns 7–8. The first marker came from `LspHighlightingPass` and the second from `LspHighlightingApplier`. A later refresh removed one before that local scenario finished. The original hosted attempts sampled the duplicate and failed. The probe changed scheduling only and is absent from the candidate.

The driver now reads document markup and checks the actual warning and error entries against the publication, including their multiplicity. The native regression exercises two distinct markers at the same span and removal of both while IntelliJ forbids the test fixture from running another highlighting pass. The shared scenario covers replacement, clearing, UTF-16 range, sibling isolation and reopening.

Independent replay of the first admission exposed two evidence defects. Replacing the initial error with an empty array in a copy of the Linux trace still gave a positive verdict. A separate check found that an edited JetBrains buffer could claim the preceding LSP publication version. The live case and reporter now check the same ordered observations. JetBrains receipts must advance on edits, stay consistent on an unchanged revision and can start a new sequence on reopen. Strict replay accepted all six original diagnostics traces and rejected each altered cell. The historical workflow still failed packaging.

## Maintainer promotion and rollback

1. Collect two successful first-attempt admission dispatches with distinct run IDs on one clean SHA. Strictly replay each plan with its own six worker artifacts and hosted job conclusions. Check the complete workflow conclusions, including packages, and retain the read-only release rehearsals. The [qualification guide](conformance-testing.md#approval-and-rollout) gives the commands and the exact native evidence for the two accepted gaps.
2. After explicit maintainer approval, enable `Enforced` for both entries in the [integration catalog](../../tools/editorium/conformance_catalog.go). The existing worker and reporter commands read these flags for ordinary tests, PRs and tagged release validation. Keep the admission profile strict.
3. In the rules applying to `main`, require **plan** and **conformance-report / report** from the GitHub Actions app. Record the prior rules and keep the existing native, distribution and security checks. The baseline had deletion and non-fast-forward protection and no required status contexts. [Planner job](https://github.com/MontFerret/editorium/actions/runs/47220142352/job/144659911225) · [Aggregate job](https://github.com/MontFerret/editorium/actions/runs/47220142352/job/144688837390)
4. Keep the top-level [Editorium validation workflow](../../.github/workflows/editorium-validation.yml) subscribed to all PRs. Go filters the worker plan inside the workflow. A documentation-only plan can complete the aggregate with zero workers. An editor-only plan runs one integration and a shared change runs both. The report runs after selected workers finish, including failures. A failed plan skips the report and the required planner check blocks the merge. Verify both contexts on representative PRs before enabling the rule. If a merge queue is introduced, add and verify the corresponding merge-group trigger before requiring these checks on the queue.
5. On tagged releases, require the tag's editor-scoped release aggregate through the existing reusable validation dependency before signing or publication. Retain installed VSIX digest verification, JetBrains package and tag verification, and recovery from original release assets. Use validation workflow dispatches with `profile=release` to rehearse.

To roll back an approved promotion, restore the prior required-check settings and revert the catalog flags to observation. Keep native and package gates active, preserve the failed run and its artifacts, and record the affected SHA and the reason for rollback. A later promotion requires a fresh admission decision.
