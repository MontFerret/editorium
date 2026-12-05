# Editorium

Native editor integrations for the [ferret programming language](https://ferretlang.org/).

Editorium brings editing, execution, and debugging of `.fql` files to your
editor. Each integration follows its editor's conventions while sharing the
same ferret language and runtime behavior. A shared conformance suite verifies
common observable behavior across integrations.

## Supported editors

| Editor | Install | Documentation |
| --- | --- | --- |
| Visual Studio Code | [VS Code Marketplace](https://marketplace.visualstudio.com/items?itemName=ferretlang.ferret-lang) | [User and development guide](extensions/vscode/README.md) |
| JetBrains IDEs (IntelliJ IDEA and GoLand) | [JetBrains Marketplace](https://plugins.jetbrains.com/plugin/36512-ferret) | [User and development guide](extensions/jetbrains/README.md) |

Prebuilt distributions are also available from [GitHub Releases](https://github.com/MontFerret/editorium/releases).

The experimental **Vim** integration provides Ferret editing, asynchronous
execution, runtime selection, and interactive debugging. The
[Vim guide](extensions/vim/README.md) covers the static and runtime ZIPs.

## Features

- Syntax highlighting and LSP-backed language intelligence, including
  diagnostics, completion, navigation, and formatting.
- Native execution of ferret queries with parameters and working directories.
- Interactive debugging with breakpoints, stepping, frames, variables, and watches.
- Local runtimes and application-hosted runtimes connected through Wire.
- Bundled `ferretd` binaries for supported platforms.

See each editor's guide for its exact capabilities and compatibility.

## Architecture

```mermaid
flowchart TD
    V["VS Code integration"] -->|LSP / execution / DAP| D["ferretd"]
    J["JetBrains integration"] -->|LSP / execution / DAP| D
    VI["Vim integration"] -->|LSP / bridge execution and DAP| D
    D --> F["Local ferret runtime"]
    D <-->|Wire| W["Application-hosted runtime"]
```

Vim runs a private `ferretd lsp` job for language intelligence. Its optional
Go bridge connects to a private or independently managed execution daemon
and starts a managed debug adapter per launch.
Static Vim editing runs inside Vim.
[ferretd](https://github.com/MontFerret/ferretd) provides the language and
runtime interfaces; Editorium adapts them to native editor APIs. Shared
conformance tests exercise those native boundaries rather than bypassing them.

## Development

Clone the repository and follow the editor-specific setup instructions above.
See the [development guide](docs/development.md) for toolchain requirements
and verification. GNU Make is the public monorepo interface:

```sh
make help
make extensions
make prepare
make build
make test
make lint
```

Scope supported commands to an editor, for example `make test vscode`.
Run the opt-in shared suite with `make test SUITE=conformance` or select a
domain using `CASE=debugger`. See the conformance guide for case selection,
evidence, and current qualification status.

### Repository layout

| Path | Responsibility |
| --- | --- |
| [extensions/](extensions/) | Native editor implementations and generated clients |
| [shared/](shared/) | Editor-independent protocol inputs |
| [tools/editorium/](tools/editorium/) | Go orchestration behind Make |
| [fixtures/](fixtures/) | Shared conformance and Wire fixtures |
| [docs/](docs/) | Architecture and development documentation |

## Documentation

- [Documentation index](docs/README.md)
- [Development and verification](docs/development.md)
- [Shared conformance testing](docs/architecture/conformance-testing.md)
- [CI dependency caching](docs/ci-caching.md)
- Release guides: [VS Code](extensions/vscode/RELEASING.md) ·
  [JetBrains](extensions/jetbrains/RELEASING.md)

## Contributing

Report bugs or propose improvements in the [issue tracker](https://github.com/MontFerret/editorium/issues).
Before submitting changes, follow the [development guide](docs/development.md)
and [review guidelines](REVIEW.md).

New integrations belong under `extensions/` and plug into the shared Go
integration catalog without changing the public Make interface.

## License

[Apache License 2.0](LICENSE).
