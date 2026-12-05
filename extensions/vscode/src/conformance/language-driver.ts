import { realpath } from 'node:fs/promises';
import { dirname, relative, isAbsolute, sep } from 'node:path';
import * as vscode from 'vscode';
import type { LanguageServerObserver } from './language-server-observer';
import type { Workbench } from './workbench';

export class LanguageDriver {
  static readonly operations = [
    'document.open',
    'document.create',
    'document.read',
    'document.edit',
    'document.save',
    'document.close',
    'diagnostics',
    'completion',
    'completion.accept',
    'definition',
    'hover',
    'signature',
    'symbols',
    'highlighting',
    'format',
    'server.status',
    'server.restart',
    'server.disrupt',
    'shutdown',
  ];
  private readonly docs = new Map<string, vscode.TextDocument>();
  private next = 0;
  constructor(
    private readonly server: Pick<
      LanguageServerObserver,
      'pid' | 'transition' | 'closing' | 'diagnostics'
    >,
    private readonly workbench: Pick<
      Workbench,
      'languageFailure' | 'acceptSuggestion' | 'close'
    >,
  ) {}

  private async snapshot(handle: string, d: vscode.TextDocument) {
    return {
      handle,
      path: await realpath(d.uri.fsPath),
      uri: d.uri.toString(),
      revision: String(d.version),
      language: d.languageId,
      text: d.getText(),
      dirty: d.isDirty,
    };
  }

  private position(d: vscode.TextDocument, value: unknown) {
    const { line, column } = value as { line: number; column: number };
    const p = new vscode.Position(line, column);
    if (!d.validatePosition(p).isEqual(p))
      throw new Error('Invalid document position ' + JSON.stringify(value));
    return p;
  }

  async dispatch(method: string, p: Record<string, unknown>): Promise<unknown> {
    if (method === 'server.status') return { pid: this.server.pid };
    if (method === 'server.restart' || method === 'server.disrupt') {
      const result = await this.server.transition(
        method === 'server.disrupt',
        p.pid as number | undefined,
      );
      return method === 'server.disrupt'
        ? { ...result, failure: await this.workbench.languageFailure() }
        : result;
    }
    if (method === 'document.open' || method === 'document.create') {
      const uri = vscode.Uri.file(String(p.path));
      const rel = relative(process.env.EDITORIUM_WORKSPACE!, uri.fsPath);
      if (!rel || rel === '..' || rel.startsWith('..' + sep) || isAbsolute(rel))
        throw new Error('Outside attempt workspace');
      if (method === 'document.create') {
        await vscode.workspace.fs.createDirectory(
          vscode.Uri.file(dirname(uri.fsPath)),
        );
        const edit = new vscode.WorkspaceEdit();
        edit.createFile(uri);
        if (!(await vscode.workspace.applyEdit(edit)))
          throw new Error('Create failed');
      }
      await vscode.commands.executeCommand('vscode.open', uri, {
        preview: false,
      });
      const d = vscode.window.activeTextEditor?.document;
      if (!d || d.uri.toString() !== uri.toString())
        throw new Error('Opened document was not selected');
      const handle = String(++this.next);
      this.docs.set(handle, d);
      return this.snapshot(handle, d);
    }
    const handle = String(p.handle);
    const d = this.document(p);
    const snapshot = () => this.snapshot(handle, d);
    switch (method) {
      case 'document.read':
        return snapshot();
      case 'document.close': {
        const observed = await snapshot();
        await vscode.window.showTextDocument(d, { preview: false });
        let listener: vscode.Disposable | undefined;
        let timer: NodeJS.Timeout | undefined;
        const closed = new Promise<void>((resolve, reject) => {
          listener = vscode.workspace.onDidCloseTextDocument((closed) => {
            if (closed === d) resolve();
          });
          timer = setTimeout(
            () =>
              reject(new Error('Document remained open: ' + d.uri.toString())),
            12_000,
          );
        });
        try {
          await Promise.all([
            closed,
            this.server.closing(d.uri),
            vscode.commands.executeCommand(
              'workbench.action.closeActiveEditor',
            ),
          ]);
        } finally {
          listener?.dispose();
          clearTimeout(timer);
        }
        this.docs.delete(handle);
        return observed;
      }
      case 'document.save':
        if (!(await d.save())) throw new Error('Save failed');
        return snapshot();
      case 'document.edit': {
        const range = p.range as { start: unknown; end: unknown } | undefined;
        const edit = new vscode.WorkspaceEdit();
        edit.replace(
          d.uri,
          range
            ? new vscode.Range(
                this.position(d, range.start),
                this.position(d, range.end),
              )
            : new vscode.Range(
                d.positionAt(0),
                d.positionAt(d.getText().length),
              ),
          String(p.text),
        );
        if (!(await vscode.workspace.applyEdit(edit)))
          throw new Error('Edit failed');
        return snapshot();
      }
      case 'diagnostics': {
        const diagnostics = await this.server.diagnostics(d);
        return { ...await snapshot(), diagnostics };
      }
      case 'format':
        await vscode.window.showTextDocument(d, { preview: false });
        await vscode.commands.executeCommand('editor.action.formatDocument');
        return snapshot();
      case 'hover': {
        const values = await vscode.commands.executeCommand<vscode.Hover[]>(
          'vscode.executeHoverProvider',
          d.uri,
          this.position(d, p.position),
        );
        return {
          ...await snapshot(),
          hover: values
            .flatMap((h) =>
              h.contents.map((c) => (typeof c === 'string' ? c : c.value)),
            )
            .join('\n'),
        };
      }
      case 'signature': {
        const result = await vscode.commands.executeCommand<vscode.SignatureHelp>(
          'vscode.executeSignatureHelpProvider',
          d.uri,
          this.position(d, p.position),
          '(',
        );
        return {
          ...await snapshot(),
          signatures: result?.signatures.map((signature) => signature.label) ?? [],
        };
      }
      case 'symbols': {
        const values = await vscode.commands.executeCommand<vscode.DocumentSymbol[]>(
          'vscode.executeDocumentSymbolProvider',
          d.uri,
        );
        const collect = (symbols: vscode.DocumentSymbol[]): vscode.DocumentSymbol[] =>
          symbols.flatMap((symbol) => [symbol, ...collect(symbol.children)]);
        const symbols = collect(values ?? []);
        const target = symbols.find((symbol) => symbol.name === p.label);
        if (!target) throw new Error('Missing outline symbol ' + String(p.label));
        const position = target.selectionRange.start;
        const editor = await vscode.window.showTextDocument(d, { preview: false });
        editor.selection = new vscode.Selection(position, position);
        return {
          ...await snapshot(),
          symbols: symbols.map((symbol) => symbol.name),
          target: { path: await realpath(d.uri.fsPath), position: { line: position.line, column: position.character } },
        };
      }
      case 'definition': {
        const values = await vscode.commands.executeCommand<
          (vscode.Location | vscode.LocationLink)[]
        >(
          'vscode.executeDefinitionProvider',
          d.uri,
          this.position(d, p.position),
        );
        const first = values[0];
        if (!first) return snapshot();
        const pos =
          'uri' in first
            ? first.range.start
            : (first.targetSelectionRange ?? first.targetRange).start;
        return {
          ...await snapshot(),
          target: {
            path: await realpath(('uri' in first ? first.uri : first.targetUri).fsPath),
            position: { line: pos.line, column: pos.character },
          },
        };
      }
      case 'completion': {
        const result =
          await vscode.commands.executeCommand<vscode.CompletionList>(
            'vscode.executeCompletionItemProvider',
            d.uri,
            this.position(d, p.position),
          );
        return {
          ...await snapshot(),
          candidates: result.items
            .filter((i) => i.kind !== vscode.CompletionItemKind.Text)
            .map((i) =>
              typeof i.label === 'string' ? i.label : i.label.label,
            ),
        };
      }
      case 'completion.accept': {
        const editor = await vscode.window.showTextDocument(d, {
          preview: false,
        });
        const cursor = this.position(d, p.position);
        editor.selection = new vscode.Selection(cursor, cursor);
        await this.workbench.acceptSuggestion(String(p.label));
        return snapshot();
      }
      case 'highlighting': {
        const legend =
          await vscode.commands.executeCommand<vscode.SemanticTokensLegend>(
            'vscode.provideDocumentSemanticTokensLegend',
            d.uri,
          );
        const tokens =
          await vscode.commands.executeCommand<vscode.SemanticTokens>(
            'vscode.provideDocumentSemanticTokens',
            d.uri,
          );
        const positions = (p.positions as unknown[]).map((raw) =>
          this.position(d, raw),
        );
        const categories = positions.map(() => 'unclassified');
        let line = 0,
          column = 0;
        for (let i = 0; i < tokens.data.length; i += 5) {
          const delta = tokens.data[i]!;
          line += delta;
          column = (delta ? 0 : column) + tokens.data[i + 1]!;
          const category = legend.tokenTypes[tokens.data[i + 3]!]!;
          positions.forEach((at, index) => {
            if (
              at.line === line &&
              at.character >= column &&
              at.character < column + tokens.data[i + 2]!
            )
              categories[index] =
                category === 'variable' ? 'identifier' : category;
          });
        }
        return { ...await snapshot(), categories };
      }
      default:
        throw new Error('Unknown language operation ' + method);
    }
  }

  document(p: Record<string, unknown>): vscode.TextDocument {
    const handle = String(p.handle);
    const document = this.docs.get(handle);
    if (!document || document.isClosed || String(document.version) !== p.revision)
      throw new Error('Expired document opening or revision ' + handle);
    return document;
  }
  async close() {
    await this.workbench.close();
  }
}
