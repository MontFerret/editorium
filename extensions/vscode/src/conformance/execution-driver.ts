import { realpath } from 'node:fs/promises';
import * as vscode from 'vscode';
import { displayExecutionPath } from '../execution/feedback';
import { ExecutionOutputObserver, type ObservedRun } from './execution-output-observer';
import type { LanguageDriver } from './language-driver';
import type { Workbench } from './workbench';

export class ExecutionDriver {
  static readonly operations = ['execution.start', 'execution.stop'];
  private readonly observer: ExecutionOutputObserver;
  private readonly actions = new Set<Promise<unknown>>();
  private readonly ids = new Set<string>();

  constructor(
    private readonly documents: LanguageDriver,
    private readonly workbench: Workbench,
    emit: (event: string, id: string, data: unknown) => void,
    observeCleanup = false,
  ) {
    this.observer = new ExecutionOutputObserver(emit, observeCleanup);
  }

  async initialize(): Promise<void> {
    await vscode.commands.executeCommand('ferret.showOutput');
  }

  async dispatch(method: string, p: Record<string, unknown>): Promise<unknown> {
    const id = String(p.id);
    switch (method) {
      case 'execution.start': {
        if (!id || this.ids.has(id)) throw new Error('Duplicate Run identity ' + id);
        const document = this.documents.document(p);
        const path = await realpath(document.uri.fsPath);
        const run: ObservedRun = {
          id,
          document,
          source: { path, uri: document.uri.toString(), revision: String(document.version) },
        };
        // Debug may have switched the panel away from the Output model.
        await vscode.commands.executeCommand('ferret.showOutput');
        await this.focus(document);
        this.observer.register(displayExecutionPath(document.uri), run);
        this.ids.add(id);
        const command = vscode.commands.executeCommand('ferret.runFile', {
          ...(typeof p.runtime === 'string' ? { runtimeName: p.runtime } : {}),
          parameters: p.bindings,
          workingDirectory: p.workingDirectory,
        });
        this.track(command, run);
        if (document.isDirty) await this.workbench.saveAndRun();
        return { id };
      }
      case 'execution.stop': {
        const run = this.observer.active(id);
        await this.focus(run.document);
        // The registered command starts cancellation before its promise waits for cleanup.
        this.track(vscode.commands.executeCommand('ferret.cancelExecution'), run);
        return { id };
      }
      default: throw new Error('Unknown Run operation ' + method);
    }
  }

  private async focus(document: vscode.TextDocument): Promise<void> {
    await vscode.window.showTextDocument(document, { preview: false });
    if (vscode.window.activeTextEditor?.document !== document)
      throw new Error('Run source did not become active: ' + document.uri.toString());
  }

  private track(command: Thenable<unknown>, run: ObservedRun): void {
    const action = Promise.resolve(command).catch((error: unknown) => this.observer.failed(run, error));
    this.actions.add(action);
    void action.then(() => this.actions.delete(action));
  }

  async close(): Promise<void> {
    try {
      for (const run of this.observer.pending()) {
        await this.focus(run.document);
        this.track(vscode.commands.executeCommand('ferret.cancelExecution'), run);
      }
      let timer: NodeJS.Timeout | undefined;
      try {
        await Promise.race([
          Promise.all([...this.actions]),
          new Promise((_, reject) => {
            timer = setTimeout(() => reject(new Error('Run commands did not settle on shutdown')), 12000);
          }),
        ]);
      } finally {
        clearTimeout(timer);
      }
    } finally {
      this.observer.dispose();
    }
  }
}
