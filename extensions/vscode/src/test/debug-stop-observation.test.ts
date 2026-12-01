import * as assert from 'node:assert/strict';
import * as vscode from 'vscode';
import { DebugObserver } from '../integration/debug-observer';

suite('Native debugger stop observations', () => {
  test('rejects a replacement stop during frame selection, even when the frame ID is reused', async () => {
    const messages = new vscode.EventEmitter<vscode.DebugProtocolMessage>();
    const observer = new DebugObserver('replacement', { onDidSendMessage: messages.event, handleMessage() {}, dispose() {} });
    try {
      const frame = { command: 'stackTrace', body: { stackFrames: [{ id: 1 }] } };
      messages.fire({ ...frame, type: 'response', seq: 1 });
      messages.fire({ type: 'event', event: 'stopped' });
      const stop = await observer.wait(m => m.event === 'stopped');
      await assert.rejects(observer.duringStop(stop, async () => {
        const selected = observer.waitAfter(stop, m => m.command === 'stackTrace');
        messages.fire({ type: 'event', event: 'stopped' });
        messages.fire({ ...frame, type: 'response', seq: 2 });
        assert.equal((await selected).seq, 2);
      }), /left the observed stop/);
    } finally { observer.dispose(); messages.dispose(); }
  });

  test('rejects Locals completed after resume', async () => {
    const messages = new vscode.EventEmitter<vscode.DebugProtocolMessage>();
    const observer = new DebugObserver('resume', { onDidSendMessage: messages.event, handleMessage() {}, dispose() {} });
    try {
      messages.fire({ type: 'event', event: 'stopped' });
      const stop = await observer.wait(m => m.event === 'stopped');
      await assert.rejects(observer.duringStop(stop, async () => {
        messages.fire({ type: 'event', event: 'continued' });
        return [{ name: 'answer', display: '41.5', type: 'Float' }];
      }), /left the observed stop/);
    } finally { observer.dispose(); messages.dispose(); }
  });
});
