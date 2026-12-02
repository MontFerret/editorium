import * as vscode from 'vscode';
import { realpath } from 'node:fs/promises';
import { DebugObserver, type DebugMessage } from '../integration/debug-observer';
import { FerretdProcesses } from '../integration/ferretd-processes';
import { observeDebugStart, requireDebugDiagnostic } from './debug-probe';
import type { RuntimeDiagnostics } from './runtime-diagnostics';
import { Workbench } from './workbench';
import { NativeDebugSession } from './native-debug-session';

export class DebugDriver {
  private document?: vscode.TextDocument;
  private breakpoint?: vscode.SourceBreakpoint;
  private observer?: DebugObserver;
  private active?: { session: string; frame: string; generation: number; stop: DebugMessage };
  private probeSequence = 0;
  private readonly native: NativeDebugSession;

  private subscriptions: vscode.Disposable[] = [];
  constructor(private readonly view: Workbench, private readonly processes: FerretdProcesses,
    private readonly emit: (event: string, session: string, data?: unknown) => void,
    private readonly diagnostics?: RuntimeDiagnostics) {
    this.native = new NativeDebugSession(view, processes, emit);
  }

  async dispatch(method: string, params: Record<string, unknown>): Promise<unknown> {
    if (method.startsWith('debug.')) return this.native.dispatch(method, params, this.document);
    switch (method) {
      case 'open': {
        this.document = await vscode.workspace.openTextDocument(vscode.Uri.file(String(params.path)));
        const opened = await vscode.window.showTextDocument(this.document);
        const folder = vscode.workspace.getWorkspaceFolder(opened.document.uri);
        return { path: await realpath(opened.document.uri.fsPath), workspace: folder && await realpath(folder.uri.fsPath) };
      }
      case 'configure': {
        const config = vscode.workspace.getConfiguration('ferret');
        await config.update('runtime.configPath', params.path, vscode.ConfigurationTarget.Workspace);
        if (!this.diagnostics) await vscode.commands.executeCommand('ferret.reloadRuntimes');
        return {};
      }
      case 'discover': return this.diagnostics ? this.view.runtimeCatalog() : this.view.catalog();
      case 'runtime.reload': return this.view.reloadRuntimes(this.runtimeDiagnostics());
      case 'runtime.processes': {
        const children = (['serve', 'dap'] as const).flatMap(mode =>
          this.processes.starts(mode).map(child => ({ mode, child })));
        if (params.waitForExit) {
          const found = children.find(({ child }) => child.pid === params.waitForExit);
          if (!found) throw new Error('Unknown daemon PID ' + params.waitForExit);
          await this.processes.closed([found.child]);
        }
        return children.map(({ mode, child }) => {
          const flag = child.spawnargs.indexOf('--runtime-config');
          return { mode, pid: child.pid, alive: child.exitCode === null && child.signalCode === null,
            config: flag < 0 ? '' : child.spawnargs[flag + 1] };
        });
      }
      case 'select': return this.view.select(String(params.name));
      case 'breakpoint': {
        if (this.breakpoint) vscode.debug.removeBreakpoints([this.breakpoint]);
        this.breakpoint = new vscode.SourceBreakpoint(new vscode.Location(this.document!.uri,
          new vscode.Position(Number(params.line), Number(params.column))));
        vscode.debug.addBreakpoints([this.breakpoint]);
        return {};
      }
      case 'launch': return params.probe ? this.probe(String(params.id), String(params.path)) : this.launch();
      case 'locals': {
        const active = this.active;
        if (!active || !this.observer || params.session !== active.session || params.frame !== active.frame ||
          params.generation !== active.generation || this.currentFrame() !== active.frame)
          throw new Error('Selected stack frame has changed');
        const values = await this.observer.duringStop(active.stop, () => this.view.locals());
        if (this.currentFrame() !== active.frame) throw new Error('Selected stack frame changed while reading Locals');
        return values;
      }
      case 'stop':
        if (!this.observer?.session || this.observer.session.id !== params.session) throw new Error('Unknown session');
        if (!this.currentFrame() || this.observer.count(m => m.event === 'terminated') !== 0)
          throw new Error('Debug session ended before Stop');
        await vscode.debug.stopDebugging(this.observer.session);
        return {};
      default: throw new Error('Unknown operation ' + method);
    }
  }

  private currentFrame(): string | undefined {
    const item = vscode.debug.activeStackItem;
    if (item && 'frameId' in item && item.session.id === this.observer?.session?.id) return String(item.frameId);
    return undefined;
  }

  private selectedFrame(): Promise<string> {
    return new Promise((resolve, reject) => {
      const check = () => {
        const frame = this.currentFrame();
        if (frame !== undefined) { listener.dispose(); clearTimeout(timer); resolve(frame); }
      };
      const listener = vscode.debug.onDidChangeActiveStackItem(check);
      const timer = setTimeout(() => { listener.dispose(); reject(new Error('No selected Ferret stack frame')); }, 12000);
      check();
    });
  }

  private async launch() {
    if (this.observer) {
      await this.processes.closed(this.processes.starts('dap'));
      this.observer.dispose();
      for (const d of this.subscriptions.splice(0)) d.dispose();
    }
    await vscode.window.showTextDocument(this.document!);
    const before = this.processes.starts('dap').length;
    const observer = new DebugObserver('Debug Current Ferret File');
    this.observer = observer;
    this.subscriptions.push(vscode.debug.onDidTerminateDebugSession(s => {
      if (s.id === observer.session?.id) { this.active = undefined; this.emit('terminated', s.id); }
    }));
    if (!await vscode.commands.executeCommand('ferret.debugFile')) throw new Error('Current-file Debug did not start');
    const ack = await observer.wait(m => m.command === 'launch');
    if (!ack.success) throw new Error(ack.message ?? 'Launch failed');
    const session = observer.session!.id;
    const children = this.processes.starts('dap').slice(before);
    if (children.length !== 1 || !children[0]?.pid) throw new Error('Cannot identify the live adapter child');
    const child = children[0];
    const pid = child.pid;
    child.once('close', () => this.emit('adapterExit', session, { pid }));
    const replacement = await observer.waitRequest(m => m.command === 'setBreakpoints' &&
      m.arguments?.source?.path === this.document?.uri.fsPath);
    const binding = await observer.wait(m => m.command === 'setBreakpoints' && m.request_seq === replacement.seq);
    const generation = 1;
    const stop = await observer.wait(m => m.event === 'stopped', generation);
    const { selected, position } = await observer.duringStop(stop, async () => {
      await vscode.commands.executeCommand('workbench.debug.action.focusVariablesView');
      const selected = await this.selectedFrame();
      const stack = await observer.waitAfter(stop, m => m.command === 'stackTrace' &&
        !!m.body?.stackFrames?.some(f => String(f.id) === selected));
      const frame = stack.body!.stackFrames!.find(f => String(f.id) === selected);
      if (!frame?.source?.path) throw new Error('Active frame missing from workbench stack trace');
      return { selected, position: { path: await realpath(frame.source.path), line: frame.line - 1, column: frame.column - 1 } };
    });
    if (this.currentFrame() !== selected) throw new Error('Selected stack frame changed during launch');
    this.active = { session, frame: selected, generation, stop };
    this.emit('stopped', session, { frame: selected, generation, reason: stop.body?.reason,
      verified: binding.body?.breakpoints?.[0]?.verified, position });
    return { session, pid, runtime: ack.body?.runtimeName };
  }

  private async probe(id: string, path: string) {
    const diagnostics = this.runtimeDiagnostics();
    const name = `${id} [${++this.probeSequence}]`;
    const before = this.processes.starts('dap').length;
    const observer = new DebugObserver(name);
    let failure: { error: unknown } | undefined;
    try {
      const { result: { started, dialogDiagnostic }, messages } = await diagnostics.debug(name, () =>
        observeDebugStart(() => vscode.debug.startDebugging(undefined, {
          type: 'ferret', request: 'launch', name, program: path,
        })));
      const startupResponse = (m: DebugMessage) => m.type === 'response' &&
        (m.command === 'launch' || (m.command === 'initialize' && m.success === false));
      if (observer.count(startupResponse) || started || (observer.session && !dialogDiagnostic)) {
        const ack = await observer.wait(startupResponse);
        if (ack.success) return { outcome: 'started', runtime: ack.body?.runtimeName };
        return { outcome: 'failed', diagnostic: ack.message };
      }
      return { outcome: 'rejected', diagnostic: dialogDiagnostic ?? requireDebugDiagnostic(id, messages) };
    } catch (error) {
      failure = { error };
      throw error;
    } finally {
      try {
        try {
          await observer.stopIfActive();
        } finally {
          observer.dispose();
          await this.processes.closed(this.processes.starts('dap').slice(before));
        }
      } catch (error) {
        if (!failure) throw error;
        throw new AggregateError([failure.error, error], `${String(failure.error)}. Cleanup failed. ${String(error)}`);
      }
    }
  }

  private runtimeDiagnostics(): RuntimeDiagnostics {
    if (!this.diagnostics) throw new Error('Runtime diagnostics require a runtime conformance case');
    return this.diagnostics;
  }

  async close() {
    try {
      await this.native.close();
      await this.observer?.stopIfActive();
      await this.processes.closed(this.processes.starts('dap'));
    } finally {
      this.observer?.dispose();
      for (const d of this.subscriptions) d.dispose();
      if (this.breakpoint) vscode.debug.removeBreakpoints([this.breakpoint]);
      this.processes.dispose();
      await this.view.close();
    }
  }
}
