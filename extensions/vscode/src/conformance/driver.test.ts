import { connect } from 'node:net';
import { createInterface } from 'node:readline';
import { once } from 'node:events';
import * as vscode from 'vscode';
import { FerretdProcesses } from '../integration/ferretd-processes';
import { extensionId } from '../test/extension-identity';
import { LanguageDriver } from './language-driver';
import { LanguageServerObserver } from './language-server-observer';
import { DebugDriver } from './debug-driver';
import { ExecutionDriver } from './execution-driver';
import { Workbench } from './workbench';
import { RuntimeDiagnostics } from './runtime-diagnostics';
import { NativeDebugSession } from './native-debug-session';

suite('Shared conformance bridge', () => {
  test('serves native editor operations', async () => {
    const executable = process.env.FERRETD_TEST_PATH!;
    const language = process.env.EDITORIUM_CASE?.startsWith('language.');
    const execution = process.env.EDITORIUM_CASE?.startsWith('execution.');
    const runtime = process.env.EDITORIUM_CASE?.startsWith('runtime.');
    const debuggerRecovery = process.env.EDITORIUM_CASE === 'debugger.suspended-host-loss';
    const [host, port] = process.env.EDITORIUM_BRIDGE!.split(':');
    const socket = connect(Number(port), host);
    await once(socket, 'connect');
    const input = createInterface({ input: socket });
    const write = (data: unknown) => socket.write(JSON.stringify(data) + '\n');
    let documents: LanguageDriver | undefined;
    let debug: DebugDriver | undefined;
    let run: ExecutionDriver | undefined;
    const observer = language || execution || runtime
      ? new LanguageServerObserver(executable)
      : undefined;
    const emit = (event: string, session: string, data?: unknown) => {
      if (!socket.destroyed && !socket.writableEnded) write({ event, session, data });
    };
    const close = async () => {
      try { await run?.close(); } finally {
        run = undefined;
        if (debug) {
          const owned = debug;
          debug = undefined;
          await owned.close();
        } else if (language && documents) {
          const owned = documents;
          documents = undefined;
          await owned.close();
        }
      }
    };
    const processes = language ? undefined : new FerretdProcesses(executable);
    let diagnostics: RuntimeDiagnostics | undefined;
    try {
      if (runtime || debuggerRecovery) diagnostics = new RuntimeDiagnostics();
      if (!language)
        await vscode.workspace
          .getConfiguration('debug')
          .update(
            'showVariableTypes',
            true,
            vscode.ConfigurationTarget.Workspace,
          );
      await vscode.workspace
        .getConfiguration('ferret')
        .update(
          'server.path',
          executable,
          vscode.ConfigurationTarget.Workspace,
        );
      if (!language) {
        const extension = vscode.extensions.getExtension(extensionId)!;
        if (diagnostics) await diagnostics.activate(() => extension.activate());
        else await extension.activate();
      }
      const workbench = await Workbench.connect(
        process.env.FERRET_TEST_USER_DATA!,
      );
      if (observer) documents = new LanguageDriver(observer, workbench);
      if (processes) debug = new DebugDriver(workbench, processes, emit, diagnostics);
      if (execution || runtime) {
        run = new ExecutionDriver(documents!, workbench, emit, runtime);
        await run.initialize();
      }
      write({
        token: process.env.EDITORIUM_TOKEN,
        protocol: 1,
        editor: 'vscode',
        version: vscode.version,
        operations: language
          ? LanguageDriver.operations
          : [
              'open',
              'configure',
              'discover',
              'select',
              'breakpoint',
              'launch',
              'locals',
              'stop',
              'shutdown',
              ...(execution || runtime ? [...LanguageDriver.operations.filter(op => op.startsWith('document.')), ...ExecutionDriver.operations] : []),
              ...(runtime || debuggerRecovery ? ['runtime.reload', 'runtime.processes'] : []),
              ...NativeDebugSession.operations,
            ],
      });
      for await (const line of input) {
        const { id, method, params } = JSON.parse(line) as {
          id: number;
          method: string;
          params: Record<string, unknown>;
        };
        try {
          if (method === 'shutdown') {
            await close();
            write({ id, result: {} });
            return;
          }
          const driver = method.startsWith('execution.') ? run
            : language || method.startsWith('document.') ? documents : debug;
          if (!driver) throw new Error('Unavailable operation ' + method);
          write({ id, result: await driver.dispatch(method, params ?? {}) });
        } catch (error) {
          write({ id, error: String(error) });
          if (method === 'shutdown') throw error;
        }
      }
      throw new Error('Runner disconnected before shutdown');
    } finally {
      input.close();
      socket.end();
      try { await close(); } finally { observer?.dispose(); processes?.dispose(); diagnostics?.dispose(); }
    }
  });
});
