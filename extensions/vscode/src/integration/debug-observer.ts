import * as vscode from 'vscode';

export interface DebugMessage {
  type: string;
  seq?: number;
  request_seq?: number;
  command?: string;
  arguments?: {
    variablesReference?: number; filter?: string; start?: number; count?: number; requestId?: number;
    expression?: string; context?: string; frameId?: number; startFrame?: number;
    source?: { path?: string };
    supportsVariablePaging?: boolean; supportsVariableType?: boolean;
  };
  event?: string;
  success?: boolean;
  message?: string;
  body?: {
    variablesReference?: number; result?: string;
    variables?: DebugVariable[];
    scopes?: Array<{ name: string; variablesReference: number }>;
    type?: string;
    namedVariables?: number;
    indexedVariables?: number;
    breakpoints?: Array<{ verified: boolean; line?: number; column?: number; message?: string }>;
    runtimeName?: string;
    totalFrames?: number;
    stackFrames?: Array<{ id: number; name?: string; source?: { path?: string }; line: number; column: number }>;
    threadId?: number;
    reason?: string;
    exitCode?: number;
    category?: string;
    output?: string;
  };
}

export interface DebugVariable {
  name: string; value: string; type?: string; variablesReference: number;
  namedVariables?: number; indexedVariables?: number; presentationHint?: { kind?: string };
}

/** Test-only observation of DAP as actually published to the editor. */
export class DebugObserver implements vscode.Disposable {
  private readonly history: DebugMessage[] = [];
  readonly requests: DebugMessage[] = [];
  private readonly changes = new vscode.EventEmitter<void>();
  private readonly tracker: vscode.Disposable;
  private editorEnded = false;
  public session?: vscode.DebugSession;
  public adapterError?: string;

  public constructor(private readonly name: string, adapter?: vscode.DebugAdapter, private readonly limit = Infinity) {
    if (adapter) {
      this.tracker = adapter.onDidSendMessage(m => this.record(m as DebugMessage));
      return;
    }
    const tracker = vscode.debug.registerDebugAdapterTrackerFactory('ferret', {
      createDebugAdapterTracker: session => {
        if (this.session || session.name !== this.name) return undefined;
        this.session = session;
        return {
          onError: error => { this.adapterError = error.message; },
          onWillReceiveMessage: (message: DebugMessage) => {
            if (this.requests.length < this.limit) this.requests.push(message);
            else this.overflow = true;
            this.changes.fire();
          },
          onDidSendMessage: (message: DebugMessage) => this.record(message),
        };
      },
    });
    this.tracker = vscode.Disposable.from(tracker, vscode.debug.onDidTerminateDebugSession(session => {
      if (session.id === this.session?.id) {
        this.editorEnded = true;
        this.changes.fire();
      }
    }));
  }

  private record(message: DebugMessage): void {
    if (this.history.length < this.limit) this.history.push(message);
    else this.overflow = true;
    this.changes.fire();
  }

  private overflow = false;

  public messages(predicate: (value: DebugMessage) => boolean, cursor = 0): DebugMessage[] {
    if (this.overflow) throw new Error('Debugger observation history overflow');
    return this.history.slice(cursor).filter(predicate);
  }

  public cursor(): number { return this.history.length; }

  public since(cursor: number, predicate: (value: DebugMessage) => boolean): Promise<DebugMessage> {
    return this.until(() => this.messages(predicate, cursor)[0], 'DAP message after action');
  }

  public count(predicate: (value: DebugMessage) => boolean): number {
    return this.history.filter(predicate).length;
  }

  public waitRequest(predicate: (value: DebugMessage) => boolean): Promise<DebugMessage> {
    return this.until(() => this.requests.find(predicate), 'DAP request');
  }

  public wait(predicate: (value: DebugMessage) => boolean, ordinal = 1): Promise<DebugMessage> {
    return this.until(() => this.history.filter(predicate)[ordinal - 1], 'DAP message');
  }

  public waitAfter(stop: DebugMessage, predicate: (value: DebugMessage) => boolean): Promise<DebugMessage> {
    const start = this.history.indexOf(stop) + 1;
    return this.until(() => this.history.slice(start).find(predicate), 'DAP message after stop');
  }

  public async duringStop<T>(stop: DebugMessage, read: () => Promise<T>): Promise<T> {
    const start = this.history.indexOf(stop);
    const check = () => {
      const invalidated = this.history.slice(start + 1).some(m =>
        ['continued', 'stopped', 'terminated', 'exited'].includes(m.event ?? '') ||
        (m.success && ['continue', 'next', 'stepIn', 'stepOut', 'restartFrame', 'goto'].includes(m.command ?? '')));
      if (start < 0 || stop.event !== 'stopped' || this.editorEnded || invalidated)
        throw new Error('Debug session left the observed stop');
    };
    check();
    const result = await read();
    check();
    return result;
  }

  public async waitForEditorEnd(): Promise<void> {
    await this.until(() => this.editorEnded || undefined, 'VS Code session termination');
  }

  public async stopIfActive(): Promise<void> {
    if (!this.session || this.editorEnded) return;
    if (!this.history.some(m => m.event === 'terminated')) {
      try {
        await vscode.debug.stopDebugging(this.session);
      } catch (error) {
        if (!this.editorEnded && !this.history.some(m => m.event === 'terminated')) throw error;
      }
    }
    // VS Code can reject a launch before registering it as a started session.
    if (this.history.some(m => m.command === 'launch' && m.success)) await this.waitForEditorEnd();
  }

  private until<T>(find: () => T | undefined, description: string): Promise<T> {
    return new Promise((resolve, reject) => {
      const check = () => {
        if (this.overflow) { clearTimeout(timer); listener.dispose(); reject(new Error('Debugger observation history overflow')); return; }
        const found = find();
        if (found !== undefined) { clearTimeout(timer); listener.dispose(); resolve(found); }
      };
      const listener = this.changes.event(check);
      const timer = setTimeout(() => {
        listener.dispose();
        const events = this.history.map(item => {
          const rows = item.body?.variables;
          return rows ? `variables(${rows.length}, ${rows[0]?.name}…${rows.at(-1)?.name})` : item.event ?? item.command;
        });
        reject(new Error(`Missing ${description} for ${this.name} after ${events.join(', ')}`));
      }, 15_000);
      check();
    });
  }

  public dispose(): void {
    this.tracker.dispose();
    this.changes.dispose();
  }
}
