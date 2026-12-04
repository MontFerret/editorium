# Ferret for Vim

Editorium's experimental Vim integration recognizes `.fql` files, highlights
Ferret v2 syntax, and sets buffer-local line and block comment leaders. Editing
uses your Vim indentation settings and color scheme. Run and Debug are planned.
Semantic diagnostics, completion, navigation, and formatting are outside this
milestone.

## Compatibility

Use classic Vim 9.0 or later in the 9.x series with syntax highlighting and
Vimscript enabled. The hosted validation targets Linux amd64 at Vim 9.0.0000,
macOS arm64 with system Vim, and Windows amd64 at Vim 9.2.1470. Refer to the
**Vim validation** checks of the candidate for verified patch versions and
platforms. The developer conformance harness requires console Vim with
`+channel`. Editing requires Vim alone. Neovim compatibility is unverified.

## Installation

Enable filetype plugins and syntax in your Vim configuration.

```vim
filetype plugin on
syntax enable
```

- **Local checkout.** Before the lines above, add
  `execute 'set runtimepath^=' . fnameescape('/path/to/editorium/extensions/vim')`
  to your vimrc. Run `:helptags /path/to/editorium/extensions/vim/doc` for `:help ferret`.
- **Vim native package.** Extract `ferret-vim.zip` into
  `~/.vim/pack/ferret/start/` on Unix-like systems or
  `$HOME/vimfiles/pack/ferret/start/` on Windows. The resulting `ferret-vim`
  directory contains `ftdetect`, `ftplugin`, `syntax`, and `doc`. Restart Vim.
- **Plugin manager.** Configure the repository subdirectory as the runtime
  root. With vim-plug, add this between its `plug#begin()` and `plug#end()` calls.

  ```vim
  Plug 'MontFerret/editorium', {'rtp': 'extensions/vim'}
  ```

Download the standalone ZIP from a passing Editorium validation run's
`ferret-vim-<attempt>` artifact, or build it from the checkout.

## Development and verification

Run these commands from the repository root with GNU Make, the repository Go
toolchain, and classic console Vim. Set `EDITORIUM_VIM` to select an alternate
Vim executable. `make lint vim` sources the runtime and checks it in real Vim
through the native suite.

```sh
make test vim SUITE=native
make test vim SUITE=conformance CASE=language.file-recognition
make package vim
make package-check vim
make test-installed vim
```

The package command writes `.dist/vim/ferret-vim.zip`. The installed check
loads that ZIP in a fresh package directory and verifies filetype, syntax,
comment options, and `:help ferret`. The shared case writes the plan, editor
and bridge logs, results and cleanup receipts under `.dist/conformance/`.
CI builds the standalone ZIP once on Linux. Each hosted worker downloads that
artifact, runs the installed check, and verifies its recorded SHA-256 against
the build job's digest. Worker artifacts retain native JUnit XML and the
installed check's receipt.
See the [conformance guide](../../docs/architecture/conformance-testing.md#vim-driver).

The plugin runtime lives in `ftdetect/`, `ftplugin/`, `syntax/`, and `doc/`.
`test/` contains the native regressions, headless driver, and installed smoke.
Use the Ferret v2 lexer and parser linked from the daemon pin when updating
syntax. The checked-in rules currently follow the
[Ferret v2.0.0-alpha.63 grammar](https://github.com/MontFerret/ferret/tree/v2.0.0-alpha.63/pkg/parser/antlr).

## Troubleshooting

- Run `:setlocal filetype?` in a `.fql` buffer. Use `:scriptnames` to confirm
  which runtime files loaded. If you explicitly set a different filetype,
  use `:setlocal filetype=ferret` to select Ferret for that buffer.
- Run `:syntax enable` if the buffer has the correct filetype and no colors.
  The plugin links to standard highlight groups in your color scheme.
- Put buffer-specific customizations in `after/ftplugin/ferret.vim` in your
  Vim configuration. Use `:verbose setlocal commentstring?` to check where
  the option was last set.
- For conformance startup failures, check `vim --version` for `+channel`,
  confirm `EDITORIUM_VIM` selects console Vim, and inspect the attempt's editor
  and bridge logs.
