import * as assert from 'node:assert/strict';
import * as vscode from 'vscode';
import { observeDebugStart, requireDebugDiagnostic } from '../conformance/debug-probe';
import { RuntimeDiagnostics } from '../conformance/runtime-diagnostics';
import { connectWorkbench } from './workbench-window';

suite('Conformance notification observer', () => {
  const reload = 'Use Ferret: Reload Runtimes to adopt the saved runtime configuration.';
  const unavailable = 'Ferret runtime "Offline" is unavailable.';
  let diagnostics: RuntimeDiagnostics;

  setup(async () => {
    diagnostics = new RuntimeDiagnostics();
    await vscode.commands.executeCommand('notifications.clearAll');
  });

  teardown(async () => {
    diagnostics.dispose();
    await vscode.commands.executeCommand('notifications.clearAll');
  });

  test('an old matching notification cannot satisfy a silent action', async () => {
    const { browser, page } = await connectWorkbench(process.env.FERRET_TEST_USER_DATA!);
    try {
      const seed = await diagnostics.command(async () => { void vscode.window.showErrorMessage(reload); });
      assert.deepEqual(seed.messages, [reload]);
      await vscode.commands.executeCommand('notifications.showList');
      await page.locator('.notifications-center.visible').getByText(reload, { exact: true }).waitFor({ timeout: 12000 });
      const { result, messages } = await diagnostics.debug('silent launch', () => observeDebugStart(async () => false));
      assert.equal(result.started, false);
      assert.throws(() => requireDebugDiagnostic('silent launch', messages),
        /silent launch expected a runtime rejection diagnostic/);
    } finally {
      try { await vscode.commands.executeCommand('notifications.hideList'); } finally { await browser.close(); }
    }
  });

  test('a prior action can publish during a silent probe without satisfying it', async () => {
    let release!: () => void;
    const gate = new Promise<void>(resolve => { release = resolve; });
    const prior = await diagnostics.command(async () => ({ published: gate.then(() => {
      void vscode.window.showErrorMessage(reload);
    }) }));

    const { result, messages } = await diagnostics.debug('delayed notification', () => observeDebugStart(async () => {
      release();
      await prior.result.published;
      return false;
    }));
    assert.equal(result.started, false);
    assert.deepEqual(prior.messages, []);
    assert.throws(() => requireDebugDiagnostic('delayed notification', messages),
      /delayed notification expected a runtime rejection diagnostic/);
  });

  test('observes identical consecutive failures and then a different reason', async () => {
    for (const message of [reload, reload, unavailable]) {
      const { messages } = await diagnostics.command(async () => { void vscode.window.showWarningMessage(message); });
      assert.equal(requireDebugDiagnostic('current action', messages), message);
    }
  });

  test('accepts a known native debug dialog and preserves other launch exceptions', async () => {
    const prefix = 'DialogService: refused to show dialog in tests. Contents: ';
    const offlineDialog = 'runtime "Offline": connect runtime "Offline": runtime unavailable\nconnection error: EOF';
    const linuxOfflineDialog = 'runtime "Offline": connect runtime "Offline": runtime unavailable\n'
      + 'write tcp 127.0.0.1:56220->127.0.0.1:42849: write: broken pipe';
    const windowsOfflineDialog = 'runtime "Offline": connect runtime "Offline": runtime unavailable\n'
      + 'write tcp 127.0.0.1:56948->127.0.0.1:56946: wsasend: An existing connection was forcibly closed by the remote host.';
    const abortedWindowsDialog = windowsOfflineDialog.replace('An existing connection was forcibly closed by the remote host.',
      'An established connection was aborted by the software in your host machine.');
    const resetLinuxDialog = linuxOfflineDialog.replace('broken pipe', 'connection reset by peer');
    for (const diagnostic of [reload, offlineDialog, linuxOfflineDialog, resetLinuxDialog, windowsOfflineDialog, abortedWindowsDialog]) {
      assert.deepEqual(await observeDebugStart(async () => {
        throw new Error(prefix + prefix + diagnostic);
      }), { started: false, dialogDiagnostic: diagnostic });
    }

    for (const unexpected of [
      new Error(reload),
      new Error(prefix + 'Unexpected adapter failure: runtime unavailable'),
      new Error(prefix + linuxOfflineDialog.replace('127.0.0.1', '10.0.0.1')),
      new Error(prefix + linuxOfflineDialog.replace('connect runtime "Offline"', 'connect runtime "Other"')),
    ]) {
      await assert.rejects(observeDebugStart(async () => { throw unexpected; }), error => error === unexpected);
    }
  });
});
