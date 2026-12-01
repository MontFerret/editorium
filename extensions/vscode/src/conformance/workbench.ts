import type { Browser, Locator, Page } from 'playwright-core';
import { connectWorkbench } from '../integration/workbench-window';
import * as vscode from 'vscode';

export class Workbench {
  private constructor(private readonly browser: Browser, private readonly page: Page) {}
  static async connect(profile: string): Promise<Workbench> {
    const { browser, page } = await connectWorkbench(profile);
    page.setDefaultTimeout(12000);
    return new Workbench(browser, page);
  }

  async languageFailure(): Promise<string> {
    const message = this.page.locator('.notifications-toasts .notification-list-item-message')
      .filter({ hasText: 'Ferret language server failed' });
    await message.waitFor();
    return message.innerText();
  }

  async saveAndRun(): Promise<void> {
    const toast = this.page.locator('.notifications-toasts .notification-list-item')
      .filter({ hasText: 'Save the document before running Ferret?' });
    await toast.getByText('Save and Run', { exact: true }).click();
  }

  async acceptSuggestion(label: string) {
    await vscode.commands.executeCommand('editor.action.triggerSuggest');
    const widget = this.page.locator('.suggest-widget.visible');
    const item = widget.locator('.monaco-list-row').filter({ has: this.page.getByText(label, { exact: true }) }).first();
    await item.dblclick();
    await widget.waitFor({state:'hidden'});
  }

  async catalog() {
    await vscode.commands.executeCommand('ferret.selectRuntime');
    const widget = this.page.locator('.quick-input-widget:visible');
    await widget.locator('.quick-input-title').filter({ hasText: 'Ferret: Select Runtime' }).waitFor();
    const rows = widget.locator('.monaco-list-row');
    // An unresolved saved entry has no provider detail.
    await rows.locator('.quick-input-list-label-meta').filter({ hasText: /\S/ }).first().waitFor();
    const names = [];
    let defaultName = '';
    for (const row of await rows.all()) {
      const name = await row.locator('.label-name').first().innerText();
      if (name === 'Daemon default') defaultName = await row.locator('.label-description').innerText();
      else names.push({ name, provider: await row.locator('.quick-input-list-label-meta').innerText() });
    }
    return { default: defaultName, entries: names };
  }

  async select(name: string) {
    const widget = this.page.locator('.quick-input-widget:visible');
    const rows = widget.locator('.monaco-list-row');
    const targets: Locator[] = [];
    for (const row of await rows.all()) {
      if (await row.locator('.label-name').first().innerText() === name) targets.push(row);
    }
    if (targets.length !== 1) throw new Error('Runtime picker matches for ' + name + ': ' + targets.length);
    await targets[0]!.click();
    await widget.waitFor({ state: 'hidden' });
    await this.catalog();
    const active = widget.locator('.monaco-list-row.focused');
    const observed = await active.locator('.label-name').first().innerText();
    await this.page.keyboard.press('Escape');
    return { name: observed };
  }

  async locals() {
    await vscode.commands.executeCommand('workbench.debug.action.focusVariablesView');
    const rows = this.page.locator('.debug-variables .monaco-list-row');
    const scope = rows.filter({ has: this.page.getByText('Locals', { exact: true }) });
    await scope.waitFor();
    if (await scope.getAttribute('aria-expanded') === 'false') await scope.locator('.monaco-tl-twistie').click();
    const scopeIndex = Number(await scope.getAttribute('data-index'));
    const level = Number(await scope.getAttribute('aria-level'));
    const rowAt = (index: number, depth = '') =>
      this.page.locator(`.debug-variables .monaco-list-row[data-index="${index}"]${depth}`);
    await rowAt(scopeIndex + 1, `[aria-level="${level + 1}"]`).locator('.value').waitFor();
    const values = [];
    for (let index = scopeIndex + 1; ; index++) {
      const row = rowAt(index);
      if (!await row.count()) break;
      const depth = Number(await row.getAttribute('aria-level'));
      if (depth <= level) break;
      if (depth !== level + 1) continue;
      values.push({
        name: (await row.locator('.name').innerText()).replace(/\s*(?:=|:)\s*$/, ''),
        type: (await row.locator('.type').allInnerTexts()).join('').replace(/\s*=\s*$/, '').trim(),
        display: await row.locator('.value').innerText(),
      });
    }
    return values;
  }
  close() { return this.browser.close(); }
}
