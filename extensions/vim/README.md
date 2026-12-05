# Ferret for Vim

Editorium’s experimental Vim integration provides Ferret syntax, live
diagnostics, completion, documentation, navigation, and formatting for
`.fql` files. It runs and debugs saved programs on native or application-hosted Wire
runtimes.

## Install

Use classic Vim 9.x. Static editing requires Vim with syntax and Vimscript.
Analysis and execution use `+job`, `+channel`, and `+timers`. Semantic
highlighting also uses `+textprop`. Hosted validation covers
Linux amd64 at Vim 9.0.0000, macOS arm64 with system Vim, and Windows amd64
at Vim 9.2.1470. The classic Vim packages have no Neovim qualification.

Enable filetype plugins and syntax in your vimrc.

~~~vim
filetype plugin on
syntax enable
~~~

Download the Vim artifact from a passing Editorium validation run. Use
`ferret-vim.zip` for static editing, or choose the ZIP for your runtime target.

| ZIP | Host |
| --- | --- |
| `ferret-vim-linux-x64.zip` | Linux amd64 |
| `ferret-vim-darwin-arm64.zip` | macOS arm64 |
| `ferret-vim-win32-x64.zip` | Windows amd64 |

Verify the ZIP with the artifact’s `checksums.txt`. Extract its ferret-vim
directory into ~/.vim/pack/ferret/start/ on Unix or
$HOME/vimfiles/pack/ferret/start/ on Windows. Install one flavor at a time.
Runtime ZIPs include the bridge, pinned ferretd, their checksums, version
metadata, and license notices. Preserve file permissions when extracting a
Unix ZIP. Opening an eligible file starts a private language job when ferretd
is available. The execution bridge starts on the first Run, Debug or catalog request.

For a checkout, prepend extensions/vim to 'runtimepath' before enabling
filetypes and syntax. With vim-plug, use the repository’s extensions/vim
subdirectory as its runtime root. Generate help tags with `:helptags` pointing
at extensions/vim/doc. For checkout-based execution, run
`make prepare vim` and configure the absolute development bridge and daemon
paths it prints. Use the daemon path for `language_server_path` to enable
analysis from a checkout.

## Edit with language intelligence

Analysis follows unsaved changes to existing local Ferret files. Save a new
buffer once to start analysis. Each open file has its own diagnostic results.

| Action | Vim interaction |
| --- | --- |
| Inspect diagnostics | `:FerretDiagnostics` opens the current file’s location list. Use `:lnext`, `:lprevious`, and `:lclose`. Signs and the list refresh as the buffer changes. |
| Complete code | In Insert mode press `CTRL-X CTRL-O`. Use Vim’s completion keys to select and accept a candidate. Ferret uses the buffer’s omnifunction only when that option is free. |
| Inspect a symbol | Put the cursor on its name and run `:FerretInfo` for the information supplied by ferretd, including available function documentation and deprecation notices. |
| Inspect a call | Put the cursor inside the argument list and run `:FerretSignature`. |
| Go to a definition | Run `:FerretDefinition` on a use. Use `CTRL-O` to return. |
| Browse declarations | Run `:FerretSymbols`. Select a symbol and press Enter to jump to it, or Escape to dismiss the outline. |
| Format the buffer | Run `:FerretFormat`. It formats the current text in one undo step, leaves the file on disk untouched, and uses the effective `shiftwidth`. |
| Restart the language job | Run `:FerretLanguageRestart`. Vim reconnects and reopens the current Ferret buffers with their unsaved text. |

Semantic highlights use the current color scheme through Ferret highlight
groups linked to standard Vim groups. Vim's static syntax remains available
while analysis starts or if the language job is unavailable. Formatting runs
only when explicitly invoked.

As in VS Code and JetBrains, analysis uses ferretd’s standalone standard-library
catalog and compiler. Run uses the selected execution runtime. Custom runtime
metadata and runtime-aware analysis are tracked upstream. [Runtime-aware
analysis investigation][investigation] · [Ferret descriptors][descriptors] ·
[Ferret discovery][discovery] · [UAPI][uapi] · [Wire][wire] ·
[Editorium adoption][editorium-adoption]

## Run and inspect output

- `:FerretRun` runs the saved `.fql` file in the current buffer. If it is modified,
  use `:w` first or explicitly authorize a normal write with `:FerretRun!`.
  An unnamed file needs a name and an initial save. Vim aborts Run if saving
  fails or the buffer remains modified. Run captures the saved bytes when the
  command is issued. If the workspace source changes during preparation, save
  the intended revision and run again. Other buffers keep their edits.
- `:FerretOutput` opens the current source’s scratch buffer, or the latest run
  from another buffer. It shows the runtime, terminal status, returned value,
  and diagnostics. An explicit JSON null remains visible. Empty output has
  no result line. Failed invocations can show partial output. The display
  caps result text at 256 KiB and 2,000 lines and explicitly marks truncation.
  Background updates leave dismissed windows closed.
- `:FerretCancel` targets the current source or output buffer. Elsewhere Vim
  cancels the sole active run or asks you to switch buffers when several are
  active. Cancellation remains pending until ferretd confirms it. If completion
  wins the race, output shows the completed result. Other files can run
  concurrently and retain their own results.

Optional Vim mappings can use `<Plug>(FerretRun)`, `<Plug>(FerretCancel)`, and
`<Plug>(FerretOutput)`. For example, add these lines.

~~~vim
nmap <leader>fr <Plug>(FerretRun)
nmap <leader>fc <Plug>(FerretCancel)
nmap <leader>fo <Plug>(FerretOutput)
~~~

## Debug a saved program

Save this as `example.fql` and put the cursor on the second line.

~~~fql
LET items = [{value: 41}]
RETURN items[0].value + 1
~~~

1. Run `:FerretBreakpoint`, then `:FerretDebug`. The breakpoint sign changes when the adapter verifies the line. At suspension a separate sign marks the actual instruction.
2. Open `:FerretVariables`. Press Enter on **Locals**, then on **items**, its first child, and **value**. The leaf shows 41. Use Enter to collapse a branch, or choose **More…** and **Previous page** for large collections.
3. Run `:FerretWatch items[0].value` to follow the value at subsequent stops. Use `:FerretEvaluate items[0].value + 1` for a single frame-scoped evaluation. Structured results expand in either view. An unsupported expression displays its own adapter error.
4. Use `:FerretStack` and press Enter on a frame to navigate and inspect its locals. The instruction sign stays at the suspended frame. Use `:FerretContinue`, then `:FerretOutput` to see the result, 42.

| Action | Interaction |
| --- | --- |
| Start | `:FerretDebug` uses the same saved-source, runtime, workspace, parameters and directory settings as Run. Save edits first or authorize a normal write with `:FerretDebug!`. For a stop at entry set `let b:ferret_debug = {'stop_on_entry': 1}`. |
| Manage breakpoints | Toggle the cursor line with `:FerretBreakpoint`. Open `:FerretBreakpoints` for requested and resolved locations, press `t` to disable or enable a row, or use `:FerretClearBreakpoints` to remove all definitions. The adapter supports unconditional line breakpoints. |
| Control execution | `:FerretContinue`, `:FerretPause`, `:FerretStepOver`, `:FerretStepInto`, `:FerretStepOut`, and `:FerretStop` operate asynchronously. Start a fresh session with `:FerretDebug` after termination. |
| Review watches | `:FerretWatches` opens the workspace’s expressions. Press `d` on an expression to remove it. Values refresh on frame selection and suspension. Breakpoint and watch definitions survive relaunches. Vim can also persist them across restarts with the uppercase-variable flag in `'viminfo'` (see `:help viminfo-!`). |
| Dismiss a view | Press `q` or use `:close` in a debugger scratch split. Closing Variables dismisses the tree and cancels outstanding reads for that view. Reopen it explicitly. Wiping the owning source requests Stop. |
| Choose a session | Each source can have one active Debug session. Issue commands from the source or its debugger split when several files are active. The output header shows state and runtime. Editing the launched source hides its instruction sign when the text differs from the snapshot. |

Debug requires the runtime-enabled package and Vim signs. Native and Wire sessions use the pinned adapter with managed runtime settings. An external `daemon_endpoint` supports Run and catalog access. Debug reports the attachment limitation before starting an adapter. To use managed Debug explicitly, remove that endpoint from your configuration, set the desired runtime configuration, and apply `:FerretReload`. [External debugger attachment](https://github.com/MontFerret/ferretd/issues/41)

Inspect `:FerretOutput` and `:messages` after a lost runtime or failed launch. Restore the application, apply any configuration change with `:FerretReload` after active sessions finish, and start a fresh Debug session. Inspection handles expire on resume. A watch expression uses the adapter’s supported evaluation syntax.

Optional mapping targets include `<Plug>(FerretDebug)`, `<Plug>(FerretBreakpoint)`, `<Plug>(FerretContinue)`, `<Plug>(FerretPause)`, `<Plug>(FerretStepOver)`, `<Plug>(FerretStepInto)`, `<Plug>(FerretStepOut)`, `<Plug>(FerretStop)`, `<Plug>(FerretStack)`, `<Plug>(FerretVariables)`, and `<Plug>(FerretWatches)`. For example:

~~~vim
nmap <leader>db <Plug>(FerretBreakpoint)
nmap <leader>dd <Plug>(FerretDebug)
nmap <leader>dn <Plug>(FerretStepOver)
~~~

## Runtime selection and configuration

Use `:FerretRuntimes` to discover the daemon catalog and inspect the selection.
Use `:FerretRuntimes {name}` to select an exact name, or `:FerretRuntimes!` to
follow the daemon default. Completion uses the last successful catalog.
Selection lasts for the Vim session. Set `g:ferret.runtime` in your vimrc for
a persistent initial selection. An offline Wire application can appear in
the catalog. An unavailable selection stays visible and Run reports the
failure rather than choosing another runtime.

| `g:ferret` key | Meaning |
| --- | --- |
| `bridge_path` | Optional path to the Vim bridge. Restart Vim to apply a bridge executable change. |
| `daemon_path` | Optional path to a separately installed ferretd. The bundled path is used when omitted in managed mode. |
| `runtime_config` | Path to the standard ferretd runtime JSON file for a managed daemon. |
| runtime | Exact initial selection. The empty string follows the daemon default. |
| `workspace_root` | Compilation workspace. By default Vim uses its effective working directory if it contains the source, or the source parent. |
| `daemon_endpoint` | Explicit independently managed ferretd endpoint. |
| `daemon_token_env` | Environment variable containing the bearer token for an explicit loopback TCP endpoint. |
| `language_enabled` | Enable live analysis. Defaults to true. Apply a change with `:FerretLanguageRestart`. |
| `language_server_path` | Path to a local ferretd executable for analysis. Defaults to the bundled executable. Apply a change with `:FerretLanguageRestart`. |

Configure these values in a trusted vimrc. Relative local paths use Vim’s
working directory. Use absolute paths when working across directories.
ferretd API 1.4 or a later minor version in major 1 is required.

~~~vim
let g:ferret = {'runtime_config': '/path/to/runtimes.json', 'runtime': 'App'}
let b:ferret_run = {'parameters': {'limit': 10}, 'working_directory': ''}
~~~

A native working-directory override resolves against the compilation workspace.
Integer parameters must be exactly representable as a double in the daemon
API. Vim reports the parameter path when an integer would lose precision.
A nonblank Wire override is sent verbatim to the application. A blank override
uses the provider default. The compiler retains the saved source’s workspace
identity. Add independent Wire applications to the daemon JSON using the
standard runtime configuration. Connect settings and TLS follow that file.
The first catalog or Run request adopts the settings. Changing the config path
or its contents requires `:FerretReload`. Wait for active runs to finish cleanup
first. A catalog request can retry discovery against a live daemon. Use Reload
to repair a failed replacement.

### External daemon ownership

Set `daemon_endpoint` to attach to a local Unix socket, Windows named pipe, or
authenticated IPv4 loopback TCP endpoint supported by ferretd. For TCP, name
the environment variable that contains the token with `daemon_token_env`. Set
the runtime catalog on the external daemon and omit `daemon_path` and
`runtime_config` when attaching. The daemon owner must register the workspace
root through the Workspace API. Vim uses that registration and will report
the root if it is missing or removed. Vim creates and closes its own run
sessions and executions. The owner retains the shared workspace and daemon.

A Vim-managed daemon is private to Vim, as the VS Code and JetBrains execution
daemons are private to their integration. Vim additionally offers explicit
attachment as described above. Vim closes its private daemon and workspaces
at exit or on reload. Deleting or wiping a source buffer requests cancellation
of that buffer’s run. The execution daemon can remain idle during analysis. [ferretd daemon API](https://github.com/MontFerret/ferretd/blob/v1.0.0-alpha.15/docs/development/daemon.md)

## Development and verification

~~~sh
make prepare vim
make lint vim
make test vim SUITE=native
make test vim SUITE=conformance
make package vim
make package-check vim
make test-installed vim
make package vim TARGET=darwin-arm64
make package-check vim TARGET=darwin-arm64
make test-installed vim TARGET=darwin-arm64
~~~

Use `EDITORIUM_VIM` for an alternate console executable. Runtime tests require
local loopback. The native suite uses the pinned daemon. The shared Go runner
drives Vim through the native driver and asserts language features, runtime
transitions, execution, debugger controls, inspection, and Wire fixture behavior. Installed validation uses
the downloaded ZIPs in isolated native package directories. It exercises
static editing, tests the bundled language job, runs a local program, and
verifies Wire cancellation, local and Wire debugging, failed launch cleanup, and sibling session survival. Reports include editor, candidate,
daemon and installed archive identity, along with command and cleanup
evidence. [Shared conformance guide](../../docs/architecture/conformance-testing.md#vim-driver)

The plugin owns commands, settings, the run-to-buffer association, and scratch
output. Its editor-local Go bridge handles versioned, bounded JSON lines on
private job pipes and delegates daemon negotiation, catalog, workspaces, and
execution to ferretd’s Go client. ferretd uses upstream Wire clients for
application runtimes. The bridge manages a private daemon when needed and
owns each run’s acquisition, cancellation, and cleanup. For Debug, the bridge owns a per-launch pinned `ferretd dap` child. The adapter owns local execution or the Wire connection to the application. [Vim debugger architecture](../../docs/architecture/vim-debugger.md)

The separate Go module is checked against `ferretd.json` during
build. Installed binaries never depend on the fixture-only catalog proxy.

For troubleshooting, use `:messages` for language startup and connection
errors, and `:FerretOutput` for Run. Check `:version` for job, channel, timer,
and text-property support. Check `:scriptnames` if the commands are missing
and `:setlocal filetype?` for file recognition. Use `:setlocal omnifunc?` to
see the active completion provider. After fixing a language binary or
connection problem, use `:FerretLanguageRestart`.

[investigation]: ../../docs/architecture/runtime-aware-language-analysis.md
[descriptors]: https://github.com/MontFerret/ferret/issues/1101
[discovery]: https://github.com/MontFerret/ferret/issues/1102
[uapi]: https://github.com/MontFerret/api/issues/6
[wire]: https://github.com/MontFerret/wire/issues/21
[editorium-adoption]: https://github.com/MontFerret/editorium/issues/37
