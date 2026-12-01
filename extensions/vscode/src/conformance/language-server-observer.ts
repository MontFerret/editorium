import { channel } from 'node:diagnostics_channel';
import type { ChildProcess } from 'node:child_process';
import { EventEmitter, once } from 'node:events';
import { relative } from 'node:path';
import { PassThrough } from 'node:stream';
import { StreamMessageReader } from 'vscode-jsonrpc/node';
import type { PublishDiagnosticsParams } from 'vscode-languageserver-protocol';
import * as vscode from 'vscode';

/** The tee only observes publications on the production client's transport. */
export class LanguageServerObserver {
  private readonly changes = new EventEmitter();
  private readonly published = new Map<string, PublishDiagnosticsParams>();
  private readonly closures = new Map<string, number>();
  private child?: ChildProcess;
  private readonly spawns = channel('child_process');
  private readonly listener = vscode.languages.onDidChangeDiagnostics(() =>
    this.changes.emit('change'),
  );

  constructor(private readonly executable: string) {
    this.spawns.subscribe(this.created);
  }

  private readonly created = (message: unknown) => {
    const child = (message as { process: ChildProcess }).process;
    child.once('spawn', () => {
      if (
        relative(this.executable, child.spawnfile) ||
        child.spawnargs[1] !== 'lsp'
      )
        return;
      this.child = child;
      this.published.clear();
      const tee = new PassThrough();
      const reader = new StreamMessageReader(tee);
      const subscription = reader.listen((message) => {
        if (
          this.child !== child ||
          !('method' in message) ||
          message.method !== 'textDocument/publishDiagnostics'
        )
          return;
        const report = (
          message as unknown as { params: PublishDiagnosticsParams }
        ).params;
        if (report.version === undefined) {
          this.published.delete(report.uri);
          this.closures.set(
            report.uri,
            (this.closures.get(report.uri) ?? 0) + 1,
          );
        } else this.published.set(report.uri, report);
        this.changes.emit('change');
      });
      child.stdout!.pipe(tee);
      child.once('close', () => {
        subscription.dispose();
        reader.dispose();
        tee.destroy();
        if (this.child === child) {
          this.child = undefined;
          this.published.clear();
        }
        this.changes.emit('change');
      });
    });
  };

  get pid() {
    return this.child?.pid ?? 0;
  }

  async transition(disrupt: boolean, expected?: number) {
    const child = this.child;
    if (expected !== undefined && child?.pid !== expected)
      throw new Error('Language server identity changed');
    const signal = AbortSignal.timeout(15_000);
    const closed = child && once(child, 'close', { signal });
    const action = disrupt
      ? Promise.resolve(child!.kill())
      : vscode.commands.executeCommand('ferret.restartLanguageServer');
    await Promise.all([closed, action]);
    return { pid: child?.pid ?? 0 };
  }

  async closing(uri: vscode.Uri) {
    const key = uri.toString();
    if (!this.published.has(key)) return;
    const previous = this.closures.get(key) ?? 0;
    const signal = AbortSignal.timeout(12_000);
    while ((this.closures.get(key) ?? 0) === previous) {
      try {
        await once(this.changes, 'change', { signal });
      } catch {
        throw new Error('No close publication for ' + key);
      }
    }
  }

  async diagnostics(document: vscode.TextDocument) {
    const version = document.version;
    const uri = document.uri.toString();
    const signal = AbortSignal.timeout(12_000);
    for (;;) {
      const report = this.published.get(uri);
      const current = vscode.languages.getDiagnostics(document.uri);
      if (document.isClosed || version !== document.version)
        throw new Error('Document changed during analysis');
      if (
        report?.version === version &&
        current.length === report.diagnostics.length &&
        report.diagnostics.every((raw) =>
          current.some(
            (d) =>
              d.message === raw.message &&
              d.severity + 1 === raw.severity &&
              d.range.start.line === raw.range.start.line &&
              d.range.start.character === raw.range.start.character &&
              d.range.end.line === raw.range.end.line &&
              d.range.end.character === raw.range.end.character,
          ),
        )
      ) {
        return current.map((d) => ({
          severity: vscode.DiagnosticSeverity[d.severity]!.toLowerCase(),
          message: d.message,
          range: {
            start: {
              line: d.range.start.line,
              column: d.range.start.character,
            },
            end: { line: d.range.end.line, column: d.range.end.character },
          },
        }));
      }
      try {
        await once(this.changes, 'change', { signal });
      } catch {
        throw new Error(
          'Diagnostics deadline: ' +
            JSON.stringify({
              uri,
              version,
              pid: this.pid,
              published: report,
              visible: current,
            }),
        );
      }
    }
  }

  dispose() {
    this.listener.dispose();
    this.spawns.unsubscribe(this.created);
  }
}
