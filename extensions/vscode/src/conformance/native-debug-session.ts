import * as vscode from 'vscode';
import { realpath } from 'node:fs/promises';
import { DebugObserver, type DebugMessage, type DebugVariable } from '../integration/debug-observer';
import type { FerretdProcesses } from '../integration/ferretd-processes';
import { HeldVariableReply } from '../integration/held-variable-reply';
import { frameDestinationMatches } from './frame-navigation';
import { DebugTree, type DebugPane } from './debug-tree';
import type { Workbench } from './workbench';

type Inspection = { id: string; frame: string; generation: number; node: string; sequence?: number;
  rows?: number; firstName?: string; firstDisplay?: string };
type Node = { pane: DebugPane; path: string[]; variable: DebugVariable; generation: number; frame: string };
type Position = { path: string; line: number; column?: number };
type Frame = { handle: string; name?: string; position: Position };
const operations = [
  'debug.breakpoints', 'debug.launch', 'debug.bindings', 'debug.scope', 'debug.frames', 'debug.selectFrame',
  'debug.evaluate', 'debug.expand', 'debug.control', 'debug.capabilities', 'debug.watch.add', 'debug.watch.read',
  'debug.watch.remove', 'debug.inspection.start', 'debug.inspection.release',
];

export class NativeDebugSession {
  static readonly operations = operations;
  private readonly tree: DebugTree;
  private observer?: DebugObserver;
  private readonly nodes = new Map<string, Node>();
  private readonly expanded = new Map<DebugPane, string[]>();
  private range?: { parent?: string[]; leaf: string[] };
  private breakpoints: vscode.SourceBreakpoint[] = [];
  private subscriptions: vscode.Disposable[] = [];
  private generation = 0;
  private stackCursor = 0;
  private nextHandle = 0;
  private stopMessage?: DebugMessage;
  private active = false;
  private shutdownCursor?: number;
  private gate?: HeldVariableReply;
  private inspection?: Inspection;
  private heldPath?: string[];
  private inspectionFailure?: unknown;
  private watch?: { id: string; expression: string };

  constructor(private readonly view: Workbench, private readonly processes: FerretdProcesses,
    private readonly emit: (event: string, session: string, data?: unknown) => void) {
    this.tree = new DebugTree(view.page);
  }

  async dispatch(method: string, args: Record<string, unknown>, document?: vscode.TextDocument) {
    switch (method) {
      case 'debug.breakpoints':
        vscode.debug.removeBreakpoints(this.breakpoints);
        this.breakpoints = (args.lines as number[]).map(line =>
          new vscode.SourceBreakpoint(new vscode.Location(document!.uri, new vscode.Position(line, 0))));
        vscode.debug.addBreakpoints(this.breakpoints);
        if (args.live === true) {
          const expected = this.breakpoints.map(bp => bp.location.range.start.line + 1);
          await this.tracker.waitAfter(this.stopMessage!, m => m.command === 'setBreakpoints' && m.success === true &&
            m.body?.breakpoints?.length === expected.length &&
            m.body.breakpoints.every((bp, index) => bp.verified && bp.line === expected[index]));
        }
        return {};
      case 'debug.launch': return this.launch(document!, args.parameters);
      case 'debug.capabilities': return { distantRange: true };
      case 'debug.inspection.release': this.checkedFrame(args); return this.release(String(args.id));
    }
    const frame = this.checkedFrame(args);
    switch (method) {
      case 'debug.bindings': return this.bindings();
      case 'debug.frames': return this.frames();
      case 'debug.selectFrame': return this.selectFrame(String(args.target));
      case 'debug.scope': return this.scope(frame, String(args.scope));
      case 'debug.evaluate': return this.evaluate(frame, String(args.expression));
      case 'debug.control': return this.control(String(args.action), args.expectStop === true);
      case 'debug.expand': return this.expand(this.node(frame, String(args.node)), String(args.continuation), String(args.view), Number(args.offset), args.rendered === true);
      case 'debug.watch.add': return this.addWatch(String(args.expression));
      case 'debug.watch.read': return this.readWatch(frame, String(args.watch));
      case 'debug.watch.remove': return this.removeWatch(String(args.watch));
      case 'debug.inspection.start': return this.hold(frame, String(args.node));
      default: throw new Error('Unknown debugger operation ' + method);
    }
  }

  private get tracker() {
    if (!this.observer) throw new Error('No observed native Debug session');
    return this.observer;
  }

  private frame() {
    const item = vscode.debug.activeStackItem;
    return item && 'frameId' in item && item.session.id === this.tracker.session?.id ? String(item.frameId) : undefined;
  }

  private checkedFrame(args: Record<string, unknown>) {
    const frame = this.frame();
    if (!frame || !this.active || frame !== args.frame || args.generation !== this.generation || args.session !== this.tracker.session?.id) {
      throw new Error('Expired native session, stop or frame');
    }
    return frame;
  }

  private node(frame: string, handle: string) {
    const node = this.nodes.get(handle);
    if (!node || node.frame !== frame || node.generation !== this.generation) throw new Error('Expired debugger node ' + handle);
    return node;
  }

  private row(frame: string, pane: DebugPane, path: string[], v: DebugVariable, display?: string) {
    const handle = String(++this.nextHandle);
    const kind = v.presentationHint?.kind === 'virtual'
      ? (/^\[\d+…\]$/.test(v.name) ? 'continuation' : /^\[/.test(v.name) ? 'range' : 'group')
      : 'value';
    if (this.nodes.size >= 4096) throw new Error('Debugger value history overflow');
    this.nodes.set(handle, { pane, path: [...path, v.name], variable: v, generation: this.generation, frame });
    return { handle, name: v.name, display: display ?? v.value, type: v.type, expandable: v.variablesReference > 0,
      kind, named: v.namedVariables, indexed: v.indexedVariables, native: display !== undefined };
  }

  private async launch(document: vscode.TextDocument, parameters: unknown) {
    await this.closeSession();
    await vscode.window.showTextDocument(document);
    const config = vscode.workspace.getConfiguration('ferret', document.uri);
    await config.update('run.parameters', parameters ?? {}, vscode.ConfigurationTarget.Workspace);
    const before = this.processes.starts('dap').length;
    const observer = new DebugObserver('Debug Current Ferret File', undefined, 2048);
    this.observer = observer;
    this.generation = 0;
    this.shutdownCursor = undefined;
    if (process.env.EDITORIUM_CASE === 'debugger.stale-inspection') {
      const gate = new HeldVariableReply();
      this.gate = gate;
      this.processes.onDapSpawn = child => gate.intercept(child.stdout!);
    }
    this.subscriptions.push(vscode.debug.onDidTerminateDebugSession(session => {
      if (session.id !== observer.session?.id) return;
      this.active = false;
      const exitCode = observer.messages(m => m.event === 'exited').at(-1)?.body?.exitCode;
      const diagnostic = observer.messages(m => m.event === 'output' && m.body?.category === 'stderr')
        .map(m => m.body?.output).join('');
      const shutdown = this.shutdownCursor === undefined ? [] : observer.requests.slice(this.shutdownCursor)
        .filter(q => q.command === 'terminate' || q.command === 'disconnect');
      const rejected = observer.messages(m => m.type === 'response' && m.success === false &&
        shutdown.some(q => q.seq === m.request_seq) &&
        // The inline transport settles outstanding requests when its child closes.
        !(m.seq === 0 && m.message === 'Ferret debug adapter closed.'))[0];
      this.emit('terminated', session.id, { exitCode, diagnostic,
        transportFailure: observer.adapterError ?? (rejected && (rejected.message || 'Adapter rejected shutdown')),
        stopRequested: this.shutdownCursor !== undefined, shutdownRequested: shutdown.length > 0 });
    }));
    const first = this.nextStop(0);
    if (!await vscode.commands.executeCommand('ferret.debugFile')) throw new Error('Current-file Debug did not start');
    const ack = await observer.wait(m => m.type === 'response' && m.command === 'launch');
    if (!ack.success) throw new Error(ack.message ?? 'Native Debug launch failed');
    const children = this.processes.starts('dap').slice(before);
    if (children.length !== 1 || !children[0]?.pid) throw new Error('Could not identify the owned adapter process');
    const child = children[0];
    const session = observer.session!.id;
    child.once('close', (code, signal) => this.emit('adapterExit', session, { pid: child.pid, code, signal, forced: child.killed }));
    await first;
    return { session, pid: child.pid, runtime: ack.body?.runtimeName };
  }

  private nextStop(cursor: number) {
    const observer = this.tracker;
    const wait = (async () => {
      const stop = await observer.since(cursor, m => m.event === 'stopped');
      await vscode.commands.executeCommand('workbench.debug.action.focusCallStackView');
      const stack = await observer.waitAfter(stop, m => m.command === 'stackTrace' &&
        !!m.body?.stackFrames?.length &&
        (observer.requests.find(request => request.seq === m.request_seq)?.arguments?.startFrame ?? 0) === 0);
      const [frame] = await this.mapFrames(stack.body!.stackFrames!.slice(0, 1));
      const item = await this.selectedFrame(frame!.handle);
      if (this.observer !== observer) return;
      this.stopMessage = stop;
      this.stackCursor = cursor;
      this.generation++;
      this.active = true;
      this.nodes.clear();
      this.expanded.clear();
      this.range = undefined;
      this.emit('stopped', observer.session!.id, { frame: item, position: frame!.position,
        reason: stop.body?.reason, generation: this.generation });
    })();
    // Terminal Continue is allowed. Keep an observed failure for the next synchronous check.
    void wait.catch(error => {
      if (this.observer !== observer) return;
      this.inspectionFailure = error;
      this.emit('debugObservationError', observer.session?.id ?? '', { error: String(error) });
    });
    return wait;
  }

  private selectedFrame(target?: string): Promise<string> {
    return new Promise((resolve, reject) => {
      const check = () => {
        const frame = this.frame();
        if (frame && (!target || frame === target)) { clearTimeout(timer); sub.dispose(); resolve(frame); }
      };
      const sub = vscode.debug.onDidChangeActiveStackItem(check);
      const timer = setTimeout(() => { sub.dispose(); reject(new Error('Missing native stack selection ' + (target ?? ''))); }, 12000);
      check();
    });
  }

  private async stack(all: boolean): Promise<Frame[]> {
    const observer = this.tracker;
    const stop = this.stopMessage!;
    const current = this.frame();
    const accept = (m: DebugMessage) => m.command === 'stackTrace' && !!m.body?.stackFrames?.some(f => String(f.id) === current);
    const response = await observer.waitAfter(stop, accept);
    const first = response.body?.stackFrames ?? [];
    if (!all) return this.mapFrames(first);
    const total = response.body?.totalFrames ?? first.length;
    const render = () => {
      const ordered = new Map<number, typeof first[number]>();
      for (const m of observer.messages(m => m.command === 'stackTrace' && m.type === 'response', this.stackCursor)) {
        const request = observer.requests.find(q => q.seq === m.request_seq);
        const start = request?.arguments?.startFrame ?? 0;
        (m.body?.stackFrames ?? []).forEach((frame, index) => ordered.set(start + index, frame));
      }
      return Array.from(ordered).sort(([left], [right]) => left - right).map(([, frame]) => frame);
    };
    if (render().length < total) {
      await observer.since(this.stackCursor, m => m.command === 'stackTrace' && render().length >= total);
    }
    return this.mapFrames(render());
  }

  private async mapFrames(rows: NonNullable<NonNullable<DebugMessage['body']>['stackFrames']>): Promise<Frame[]> {
    return Promise.all(rows.map(async row => {
      if (!row.source?.path) throw new Error('Native frame lacks a local source');
      return { handle: String(row.id), name: row.name,
        position: { path: await realpath(row.source.path), line: row.line - 1, column: row.column > 0 ? row.column - 1 : undefined } };
    }));
  }

  private async frames() {
    await vscode.commands.executeCommand('workbench.debug.action.focusCallStackView');
    // The initial request may contain only the top frame. A rendered row proves the native stack refreshed.
    await this.view.page.locator('.debug-call-stack .stack-frame').first().waitFor();
    return this.stack(true);
  }

  private async selectFrame(target: string) {
    const frames = await this.frames();
    const matching = frames.find(f => f.handle === target);
    if (!matching?.name) throw new Error('Unknown native frame ' + target);
    const row = this.view.page.locator('.debug-call-stack .stack-frame').filter({
      has: this.view.page.getByText(matching.name, { exact: true }),
    });
    const selected = this.selectedFrame(target);
    const navigation = new Promise<vscode.TextEditor>((resolve, reject) => {
      const check = () => {
        const ed = vscode.window.activeTextEditor;
        if (ed && frameDestinationMatches(ed.document.uri, ed.selection.active.line, matching.position.path, matching.position.line)) {
          clearTimeout(timer); changes.dispose(); resolve(ed);
        }
      };
      const changes = vscode.Disposable.from(vscode.window.onDidChangeActiveTextEditor(check), vscode.window.onDidChangeTextEditorSelection(check));
      const timer = setTimeout(() => { changes.dispose(); reject(new Error('Native frame navigation did not reach ' + JSON.stringify(matching))); }, 12000);
      check();
    });
    const [frame, editor] = await Promise.all([selected, navigation, row.click()]);
    return { frame, position: { path: await realpath(editor.document.uri.fsPath),
      line: editor.selection.active.line, column: editor.selection.active.character } };
  }

  private async bindings() {
    return Promise.all(this.breakpoints.map(async bp => {
      const binding = await this.tracker.session!.getDebugProtocolBreakpoint(bp) as {
        verified?: boolean; source?: { path?: string }; line?: number; column?: number;
      } | undefined;
      const path = await realpath(bp.location.uri.fsPath);
      return { requested: { path, line: bp.location.range.start.line, column: bp.location.range.start.character },
        resolved: binding?.line ? { path: binding.source?.path ? await realpath(binding.source.path) : path,
          line: binding.line - 1, column: binding.column ? binding.column - 1 : undefined } : undefined,
        verified: binding?.verified === true };
    }));
  }

  private async scope(frame: string, name: string) {
    await vscode.commands.executeCommand('workbench.debug.action.focusVariablesView');
    const scope = this.view.page.locator('.debug-variables .monaco-list-row').filter({
      has: this.view.page.getByText(name, { exact: true }),
    }).first();
    await scope.waitFor();
    const observation = await this.tracker.waitAfter(this.stopMessage!, m => m.command === 'scopes' &&
      this.tracker.requests.some(q => q.seq === m.request_seq && String(q.arguments?.frameId) === frame));
    const ref = observation.body?.scopes?.find(s => s.name === name)?.variablesReference;
    if (!ref) throw new Error('Native scope has no reference: ' + name);
    if (await scope.getAttribute('aria-expanded') === 'false') await scope.locator('.monaco-tl-twistie').click();
    const reply = await this.response(ref, undefined, 0, this.stopMessage!);
    if (!reply.success) throw new Error(reply.message);
    const variables = reply.body?.variables ?? [];
    if (variables.length) {
      try { await this.tree.value(this.tree.row('variables', variables[0]!.name)); }
      catch (error) {
        throw new Error(String(error) + ' visible names ' + JSON.stringify(await this.tree.rows('variables').locator('.name').allTextContents()));
      }
    }
    const visible = await this.tree.directChildren('variables', scope);
    const rows = [];
    for (const variable of variables) {
      // Smaller workbench viewports may virtualize some children of the scope.
      const display = visible.find(row => row.name === variable.name)?.display ??
        await this.tree.value(await this.tree.locate('variables', [name, variable.name]));
      rows.push(this.row(frame, 'variables', [name], variable, display));
    }
    return rows;
  }

  private response(ref: number, start: number | undefined, cursor: number, stop?: DebugMessage) {
    const match = (reply: DebugMessage) => reply.command === 'variables' && this.tracker.requests.some(q =>
      q.seq === reply.request_seq && q.arguments?.variablesReference === ref &&
      (start === undefined || (q.arguments.start ?? 0) === start));
    return stop ? this.tracker.waitAfter(stop, match) : this.tracker.since(cursor, match);
  }

  private async expand(node: Node, continuation: string, view: string, offset: number, rendered: boolean) {
    const { pane, frame } = node;
    let target = continuation ? this.node(frame, continuation) : node;
    let v = target.variable;
    await vscode.commands.executeCommand(pane === 'watch' ? 'workbench.debug.action.focusWatchView' : 'workbench.debug.action.focusVariablesView');
    const root = target.path.slice(0, pane === 'watch' ? 1 : 2);
    const previous = this.expanded.get(pane);
    if (previous !== undefined && JSON.stringify(previous) !== JSON.stringify(root)) {
      await this.tree.collapse(pane, previous);
      this.range = undefined;
    }
    this.expanded.set(pane, root);
    // Ancestors have already been expanded by the gesture that produced this node.
    let parentRow = await this.tree.open(pane, target.path);
    const mixed = (v.namedVariables ?? 0) > 0 && (v.indexedVariables ?? 0) > 0;
    if (!continuation && mixed) {
      const name = view === 'named' ? 'Named' : 'Indexed';
      const group = await this.tracker.waitAfter(this.stopMessage!, m => m.command === 'variables' &&
        m.body?.variables?.some(child => child.name === name && child.presentationHint?.kind === 'virtual') === true &&
        this.tracker.requests.some(q => q.seq === m.request_seq && q.arguments?.variablesReference === v.variablesReference));
      v = group.body!.variables!.find(child => child.name === name)!;
      target = { ...node, variable: v, path: [...node.path, name] };
      parentRow = await this.tree.open(pane, target.path);
    }
    let requestStart: number | undefined;
    const count = v.indexedVariables;
    if (view === 'indexed' && count && count > 100) {
      let chunk = 100;
      while (count > chunk * 100) chunk *= 100;
      const parent = chunk > 100 ? `[${Math.floor(offset / chunk) * chunk}..${Math.min((Math.floor(offset / chunk) + 1) * chunk, count) - 1}]` : undefined;
      if (this.range) {
        if (this.range.parent && this.range.parent.at(-1) !== parent) {
          await this.tree.collapse(pane, this.range.parent);
        } else {
          await this.tree.collapse(pane, this.range.leaf);
        }
      }
      const rangePath = [...target.path];
      while (chunk >= 100) {
        const start = Math.floor(offset / chunk) * chunk;
        const name = `[${start}..${Math.min(start + chunk, count) - 1}]`;
        rangePath.push(name);
        parentRow = await this.tree.open(pane, rangePath);
        if (chunk === 100) { target = { ...target, path: rangePath }; requestStart = start; this.range = { parent: parent ? rangePath.slice(0, -1) : undefined, leaf: rangePath }; }
        chunk /= 100;
      }
    }
    const rows = pane === 'watch' && node.path.length === 1
      ? await this.tracker.waitAfter(this.stopMessage!, message => {
        if (message.command !== 'variables') return false;
        const request = this.tracker.requests.find(q => q.seq === message.request_seq)?.arguments;
        return request !== undefined && (requestStart === undefined || request.start === requestStart) &&
          this.tracker.messages(m => m.command === 'evaluate' && m.body?.variablesReference === request.variablesReference &&
            this.tracker.requests.some(q => q.seq === m.request_seq && q.arguments?.context === 'watch' &&
              q.arguments.expression === node.variable.name && String(q.arguments.frameId) === frame), this.stackCursor).length > 0;
      })
      : await this.response(v.variablesReference, requestStart, 0, this.stopMessage);
    const request = this.tracker.requests.find(q => q.seq === rows.request_seq)?.arguments;
    const requests = request ? [{ filter: request.filter, start: request.start, count: request.count }] : [];
    if (!rows.success) return { rows: [], requests, error: rows.message ?? 'Native variable expansion failed' };
    const variables = rows.body?.variables ?? [];
    const viewInfo = { name: view, count: view === 'named' ? v.namedVariables : v.indexedVariables };
    if (!variables.length) return { rows: [], requests, view: viewInfo };
    const parentIndex = Number(await parentRow.getAttribute('data-index'));
    const parentDepth = Number(await parentRow.getAttribute('aria-level'));
    // Wait for a direct child to render, regardless of its displayed value.
    const firstChild = this.tree.rows(pane).and(this.view.page.locator(`[data-index="${parentIndex + 1}"][aria-level="${parentDepth + 1}"]`));
    if (!await firstChild.count()) {
      await vscode.commands.executeCommand('list.focusDown');
    }
    try { await firstChild.waitFor(); }
    catch (error) { throw new Error(String(error) + ' native window ' + JSON.stringify(await this.tree.rows(pane).evaluateAll(rows =>
      rows.map(el => [el.getAttribute('data-index'), el.getAttribute('aria-level'), el.textContent?.slice(0, 45)])))); }
    const visible = rendered
      ? await this.tree.completeChildren(pane, parentIndex, parentDepth)
      : await this.tree.childrenAt(pane, parentIndex, parentDepth);
    if (rendered && (visible.length !== variables.length || visible.some((row, i) => row.name !== variables[i]!.name))) {
      throw new Error('Native children of ' + target.path.join('.') + ': ' + JSON.stringify(visible) +
        ', adapter names ' + JSON.stringify(variables.map(v => v.name)));
    }
    if (!visible.some(row => variables.some(child => child.name === row.name))) {
      throw new Error('No visible children from the opened page at ' + target.path.join('.'));
    }
    const observed = variables.map(child => this.row(frame, pane, target.path, child,
      visible.find(rendered => rendered.name === child.name)?.display));
    return { rows: observed, requests, view: viewInfo, next: observed.find(r => r.kind === 'continuation')?.handle };
  }

  private async evaluate(frame: string, expression: string) {
    const cursor = this.tracker.cursor();
    await vscode.commands.executeCommand('workbench.debug.action.focusRepl');
    const input = this.view.page.locator('.repl-input-wrapper textarea').first();
    await input.waitFor();
    await input.fill(expression);
    await input.press('Enter');
    const response = await this.tracker.since(cursor, m => m.command === 'evaluate' &&
      this.tracker.requests.some(q => q.seq === m.request_seq && q.arguments?.expression === expression &&
        q.arguments.context === 'repl' && String(q.arguments.frameId) === frame));
    if (!response.success) return { error: response.message ?? 'Expression failed' };
    return { value: { name: expression, kind: 'value', display: response.body?.result, type: response.body?.type } };
  }

  private async addWatch(expression: string) {
    if (this.watch) throw new Error('A native watch is already registered');
    await vscode.commands.executeCommand('workbench.debug.action.focusWatchView');
    await vscode.commands.executeCommand('debug.addToWatchExpressions', { variable: { evaluateName: expression } });
    await this.tree.row('watch', expression).waitFor();
    this.watch = { id: String(++this.nextHandle), expression };
    return { watch: this.watch.id };
  }

  private async readWatch(frame: string, id: string) {
    const watch = this.watch;
    if (!watch || watch.id !== id) throw new Error('Unknown watch registration ' + id);
    await vscode.commands.executeCommand('workbench.debug.action.focusWatchView');
    const match = (m: DebugMessage) => m.command === 'evaluate' && m.success === true &&
      this.tracker.requests.some(q => q.seq === m.request_seq && q.arguments?.expression === watch.expression &&
        q.arguments.context === 'watch' && String(q.arguments.frameId) === frame);
    const first = await this.tracker.waitAfter(this.stopMessage!, match);
    const row = this.tree.row('watch', watch.expression);
    const value = row.locator('.value').filter({ hasText: first.body?.result }).first();
    await value.waitFor();
    const reply = this.tracker.messages(match, this.stackCursor).at(-1)!;
    const result = reply.body?.result;
    return { watch: id, value: this.row(frame, 'watch', [], { name: watch.expression, value: result ?? '',
      type: reply.body?.type, variablesReference: reply.body?.variablesReference ?? 0,
      namedVariables: reply.body?.namedVariables, indexedVariables: reply.body?.indexedVariables }, await value.innerText()) };
  }

  private async removeWatch(id: string) {
    if (!this.watch || this.watch.id !== id) throw new Error('Unknown watch registration ' + id);
    const row = this.tree.row('watch', this.watch.expression);
    await row.waitFor();
    await vscode.commands.executeCommand('workbench.debug.viewlet.action.removeAllWatchExpressions');
    await row.waitFor({ state: 'detached' });
    this.watch = undefined;
    return { absent: true };
  }

  private async control(action: string, expectStop: boolean) {
    const commands: Record<string, [string, string]> = {
      over: ['stepOver', 'next'], into: ['stepInto', 'stepIn'], out: ['stepOut', 'stepOut'], continue: ['continue', 'continue'],
    };
    const session = this.tracker.session!;
    const cursor = this.tracker.cursor();
    this.active = false;
    this.nodes.clear();
    if (action === 'stop') {
      this.shutdownCursor = this.tracker.requests.length;
      await vscode.debug.stopDebugging(session);
    } else {
      const command = commands[action];
      if (!command) throw new Error('Unknown native debugger action ' + action);
      const requestCursor = this.tracker.requests.length;
      if (expectStop) this.nextStop(cursor);
      await vscode.commands.executeCommand('workbench.action.debug.' + command[0]);
      await this.tracker.waitRequest(m => m.command === command[1] && this.tracker.requests.indexOf(m) >= requestCursor);
    }
    return {};
  }

  private hold(frame: string, handle: string) {
    const node = this.node(frame, handle);
    const gate = this.gate;
    const observer = this.tracker;
    if (!gate || this.inspection) throw new Error('Inspection gate unavailable');
    const inspection: Inspection = { id: String(++this.nextHandle), generation: this.generation, frame, node: handle };
    this.inspection = inspection;
    this.heldPath = node.path;
    const held = gate.holdFirstIndexedPage(observer, node.variable.variablesReference);
    void Promise.all([held, this.tree.open(node.pane, node.path)]).then(([sequence]) => {
      if (this.inspection !== inspection || this.observer !== observer) return;
      inspection.sequence = sequence;
      inspection.rows = gate.heldRows;
      inspection.firstName = gate.firstRow?.name;
      inspection.firstDisplay = gate.firstRow?.value;
      this.emit('inspectionHeld', observer.session!.id, inspection);
    }, error => {
      if (this.inspection !== inspection || this.observer !== observer) return;
      this.inspectionFailure = error;
      this.emit('debugObservationError', observer.session!.id, { error: String(error) });
    });
    return inspection;
  }

  private async release(id: string) {
    if (this.inspectionFailure) throw this.inspectionFailure;
    const inspection = this.inspection;
    if (!inspection || inspection.id !== id || !inspection.sequence) throw new Error('No matching held inspection');
    const delivered = this.tracker.since(this.tracker.cursor(), m => m.command === 'variables' && m.request_seq === inspection.sequence);
    const [scope, name] = this.heldPath!;
    // The previous gesture focused Watch. Make the Variables viewport visible
    // while the obsolete reply is still held, especially in smaller windows.
    await vscode.commands.executeCommand('workbench.debug.action.focusVariablesView');
    const capture = await this.tree.observeVariable(scope!, name!);
    try {
      this.gate!.release();
      await delivered;
      this.emit('inspectionReleased', this.tracker.session!.id, inspection);
      this.inspection = undefined;
      // The workbench can serialize its replacement Variables refresh behind the held page.
      // Its own new request and reply form the processing boundary. No expansion is issued here.
      const scoped = await this.tracker.waitAfter(this.stopMessage!, m => m.command === 'scopes' &&
        this.tracker.requests.some(q => q.seq === m.request_seq && String(q.arguments?.frameId) === this.frame()));
      const locals = scoped.body?.scopes?.find(s => s.name === scope)?.variablesReference;
      if (!locals) throw new Error('Replacement native scope is unavailable');
      const vars = await this.response(locals, undefined, 0, this.stopMessage!);
      const ref = vars.body?.variables?.find(v => v.name === name)?.variablesReference;
      if (!ref) throw new Error('Replacement Variables row is unavailable');
      await this.response(ref, undefined, 0, this.stopMessage!);
      const { snapshots, final } = await capture.evaluate(state => state.finish());
      return { snapshots: [...snapshots, final] };
    } finally {
      await capture.evaluate(state => state.close());
      await capture.dispose();
    }
  }

  private async closeSession() {
    this.inspection = undefined;
    this.gate?.release();
    this.gate = undefined;
    this.processes.onDapSpawn = undefined;
    if (this.observer) {
      await this.observer.stopIfActive();
      await this.processes.closed(this.processes.starts('dap'));
      this.observer.dispose();
      this.observer = undefined;
    }
    this.active = false;
    this.stopMessage = undefined;
    this.inspectionFailure = undefined;
    for (const subscription of this.subscriptions.splice(0)) subscription.dispose();
  }

  async close() {
    try { await this.closeSession(); }
    finally { vscode.debug.removeBreakpoints(this.breakpoints); }
  }
}
