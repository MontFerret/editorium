import * as vscode from 'vscode';

export interface ObservedRun {
  id: string;
  document: vscode.TextDocument;
  source: { path: string; uri: string; revision: string };
  runtime?: string;
  provider?: string;
  preparation?: string;
  running?: boolean;
}

export class ExecutionOutputObserver implements vscode.Disposable {
  private readonly runs = new Map<string, ObservedRun>();
  private readonly cleanupOwners = new Map<string, string>();
  private readonly subscriptions: vscode.Disposable[];
  private output?: vscode.TextDocument;
  private consumed = 0;
  private tail = '';
  private pendingLines: string[] = [];
  private details?: { run: ObservedRun; outcome: string; lines: string[]; resultText?: string };
  private failure?: string;

  constructor(private readonly emit: (event: string, id: string, data: unknown) => void,
    private readonly observeCleanup = false) {
    this.subscriptions = [
      vscode.workspace.onDidOpenTextDocument(document => this.observe(document)),
      vscode.workspace.onDidChangeTextDocument(event => this.observe(event.document)),
      vscode.workspace.onDidCloseTextDocument(document => {
        if (document === this.output) {
          this.output = undefined;
        }
      }),
    ];
    for (const document of vscode.workspace.textDocuments) this.observe(document);
  }

  register(label: string, run: ObservedRun): void {
    if (this.failure) throw new Error(this.failure);
    if (this.runs.has(label)) throw new Error('Run already tracked for ' + label);
    this.runs.set(label, run);
    if (this.observeCleanup) this.cleanupOwners.set(label, run.id);
  }

  active(id: string): ObservedRun {
    const run = this.pending().find(candidate => candidate.id === id);
    if (!run) throw new Error('Unknown active Run ' + id);
    return run;
  }

  pending(): ObservedRun[] {
    return [...this.runs.values()];
  }

  failed(run: ObservedRun, error: unknown): void {
    if (this.pending().includes(run)) this.finish(run, 'incomplete', String(error));
  }

  private observe(document: vscode.TextDocument): void {
    if (document.uri.scheme !== 'output' || !document.uri.toString(true).includes('Ferret Execution')) return;
    // Compare the displayed lines across output model refreshes since the
    // workbench may use different newline spellings on Windows.
    const text = document.getText().replace(/\r\n/g, '\n');
    if (!this.output) {
      this.output = document;
    }
    if (document !== this.output || text.length < this.consumed || text.length > 512 * 1024 ||
      text.slice(this.consumed - this.tail.length, this.consumed) !== this.tail) {
      this.failObservation('Ferret Execution output history changed or overflowed');
      return;
    }
    for (;;) {
      const end = text.indexOf('\n', this.consumed);
      if (end < 0) break;
      const line = text.slice(this.consumed, end);
      this.consumed = end + 1;
      this.tail = text.slice(Math.max(0, this.consumed - 256), this.consumed);
      this.line(line);
    }
  }

  private line(line: string): void {
    if (line.startsWith('Cleanup failed for ')) {
      for (const [label, id] of this.cleanupOwners) {
        if (line.startsWith(`Cleanup failed for ${label}: `)) {
          this.emit('execution.cleanup', id, { raw: line });
          return;
        }
      }
      this.failure ??= line;
      return;
    }
    if (this.details) {
      const details = this.details;
      details.lines.push(line);
      if (/^(Failed in|Cancelled after|Status became unknown after) /.test(line)) {
        this.details = undefined;
        this.finish(details.run, details.outcome, details.lines.join('\n'), details.resultText);
      }
      return;
    }
    const message = line.replace(/^\[[^\]]+\] /, '');
    for (const [label, run] of this.runs) {
      if (message.startsWith(`Preparing ${label} on `)) {
        const runtime = /^(.*) \(([^()]+)\)$/.exec(message.slice(`Preparing ${label} on `.length));
        if (!runtime || run.runtime !== undefined) {
          this.failed(run, 'Ambiguous Run admission: ' + line);
          return;
        }
        [, run.runtime, run.provider] = runtime;
        run.preparation = line;
        this.emit('execution.admitted', run.id, run.source);
      } else if (message === `Running ${label}`) {
        if (run.runtime === undefined || run.running) {
          this.failed(run, 'Unexpected Run start: ' + line);
          return;
        }
        run.running = true;
        this.emit('execution.output', run.id, { raw: line });
      } else if (line.startsWith(`Completed ${label} in `)) {
        if (!run.running) {
          this.failed(run, 'Completion preceded the Run start: ' + line);
          return;
        }
        const result = this.pendingLines.join('\n').trim();
        this.finish(run, 'completed', [...this.pendingLines, line].join('\n'), result);
      } else if (line.startsWith(`Preparation cancelled for ${label} after `)) {
        this.finish(run, 'cancelled', [...this.pendingLines, line].join('\n'), this.pendingLines.join('\n').trim());
      } else if (message === `Execution failed: ${label}`) {
        this.details = { run, outcome: 'failed', lines: [line] };
      } else if (message === `Execution cancelled: ${label}`) {
        this.details = { run, outcome: 'cancelled', lines: [...this.pendingLines, line], resultText: this.pendingLines.join('\n').trim() };
      } else if (message === `Execution status unknown: ${label}`) {
        this.details = { run, outcome: 'incomplete', lines: [line] };
      } else {
        continue;
      }
      this.pendingLines = [];
      return;
    }
    if (/^(Preparing .* on |Running |Completed .* in |Execution (?:failed|cancelled|status unknown): |Preparation cancelled for )/.test(message)) {
      this.failObservation('Unattributed Ferret Execution output: ' + line);
      return;
    }
    if (line && this.runs.size > 0) this.pendingLines.push(line);
  }

  private failObservation(reason: string): void {
    this.failure ??= reason;
    for (const run of this.pending()) this.failed(run, reason);
  }

  private finish(run: ObservedRun, outcome: string, raw: string, resultText = ''): void {
    this.runs.delete([...this.runs].find(([, candidate]) => candidate === run)![0]);
    this.emit('execution.terminal', run.id, {
      outcome, raw: [run.preparation, raw].filter(Boolean).join('\n'),
      resultPresent: resultText !== '', resultText, runtime: run.runtime, provider: run.provider,
    });
  }

  dispose(): void {
    for (const subscription of this.subscriptions) subscription.dispose();
    if (this.failure) throw new Error(this.failure);
  }
}
