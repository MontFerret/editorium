# Vim debugger

Vim owns source buffers, signs, frame navigation, watch definitions and the
scratch views. Its existing private JSON-lines bridge owns admission and one
pinned `ferretd dap` process per debug session. The bridge uses go-dap framing
and preserves ferretd’s runtime-selection capability and launch acknowledgment.
The adapter owns execution semantics and uses the official Wire client when
the selected runtime is an application. The language job remains independent.

| Capability | VS Code | JetBrains | Vim |
| --- | --- | --- | --- |
| Launch and saved source | Debug configuration | Debug executor | `:FerretDebug[!]`, shared Run inputs |
| Local and Wire selection | Runtime picker | Runtime picker | `:FerretRuntimes`, exact launch acknowledgment |
| Breakpoints and instruction location | Source breakpoints | XDebugger breakpoints | Path-keyed definitions, verified signs and a separate instruction sign |
| Continue, pause, step in/over/out, terminate | Debug controls | XDebugger controls | Asynchronous Ex commands |
| Call stack and frame selection | Call Stack | Frames | Stack split with Enter navigation |
| Scopes and structured values | Variables | XValue trees | Variables split, bounded forward and backward pages |
| Watches and evaluation | Watch and Debug Console | Watches and evaluator | Workspace watches and frame-scoped Evaluate split |
| Cancel a held native inspection read | Native forwarding evidence | Native component evidence | Shared provider-interruption check from a Vim gesture |

A launch uses the catalog and configuration accepted by Run. The bridge checks
the saved source and configuration fingerprints during startup, sends effective
parameters and directory, and checks the adapter's runtime acknowledgment. An
independently managed serve endpoint has no DAP attachment contract. Debug
reports this at admission. The owner retains the external registration and
daemon. [Upstream attachment request](https://github.com/MontFerret/ferretd/issues/41)

The session actor serializes DAP messages and editor commands. Starting,
running, suspended and terminating states derive from the handshake, adapter
events and explicit Stop. Process exit, target exit, diagnostics and forced
cleanup determine the terminal receipt. A Stop during startup sends disconnect and waits for rollback acknowledgment.
The pinned Wire client settles an allocation already in flight before closing
its binding. After publication, Stop uses terminate and awaits termination.
Each child is closed and reaped.
Reload waits for active work. Buffer deletion, bridge shutdown and Vim exit
request cleanup for the affected owned sessions.

Each stop gets a generation. A frame selection scopes subsequent requests to
an adapter frame ID. Resume, a new stop, frame replacement and termination
invalidate inspection. The bridge correlates sequence numbers and cancels
outstanding variable reads by request ID. Vim additionally checks the owning
tree and node revision when delivering a page. Dismissed splits stay closed.
The adapter supplies type, counts, errors and handles. Vim requests at most
100 children at a time, replaces the displayed page, and uses a short final
page for unknown totals. Fetching a parent never recursively fetches its
descendants.

Run the native, shared and installed suites described in the [Vim guide](../../extensions/vim/README.md#development-and-verification).
The shared runner checks both editor observations and independent Wire
receipts. [Shared debugger inventory](conformance-testing.md#debugging-and-inspection)
