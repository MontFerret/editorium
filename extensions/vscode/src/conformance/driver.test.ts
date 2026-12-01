import { connect } from 'node:net';
import { createInterface } from 'node:readline';
import { once } from 'node:events';
import * as vscode from 'vscode';
import { FerretdProcesses } from '../integration/ferretd-processes';
import { extensionId } from '../test/extension-identity';
import { LanguageDriver } from './language-driver';
import { LanguageServerObserver } from './language-server-observer';
import { DebugDriver } from './debug-driver';
import { Workbench } from './workbench';

suite('Shared conformance bridge', () => {
  test('serves native editor operations', async () => {
    const executable = process.env.FERRETD_TEST_PATH!;
    const language = process.env.EDITORIUM_CASE?.startsWith('language.');
    const [host, port] = process.env.EDITORIUM_BRIDGE!.split(':');
    const socket = connect(Number(port), host);
    await once(socket, 'connect');
    const input = createInterface({ input: socket });
    const write = (data: unknown) => socket.write(JSON.stringify(data) + '\n');
    let driver: LanguageDriver | DebugDriver | undefined;
    const observer = language
      ? new LanguageServerObserver(executable)
      : undefined;
    try {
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
      if (!language)
        await vscode.extensions.getExtension(extensionId)!.activate();
      const workbench = await Workbench.connect(
        process.env.FERRET_TEST_USER_DATA!,
      );
      driver = language
        ? new LanguageDriver(observer!, workbench)
        : new DebugDriver(
            workbench,
            new FerretdProcesses(executable),
            (event, session, data) => {
              if (!socket.destroyed) write({ event, session, data });
            },
          );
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
            const owned = driver;
            driver = undefined;
            await owned!.close();
            write({ id, result: {} });
            return;
          }
          write({ id, result: await driver!.dispatch(method, params ?? {}) });
        } catch (error) {
          write({ id, error: String(error) });
          if (method === 'shutdown') throw error;
        }
      }
      throw new Error('Runner disconnected before shutdown');
    } finally {
      input.close();
      socket.end();
      await driver?.close();
      observer?.dispose();
    }
  });
});
