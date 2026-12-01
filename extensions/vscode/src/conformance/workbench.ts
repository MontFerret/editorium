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
    const catalog = await this.runtimeCatalog();
    return { default: catalog.default, entries: catalog.entries };
  }

  async runtimeCatalog() {
    await vscode.commands.executeCommand('ferret.selectRuntime');
    const widget = this.page.locator('.quick-input-widget:visible');
    await widget.locator('.quick-input-title').filter({ hasText: 'Ferret: Select Runtime' }).waitFor();
    const provider = widget.locator('.quick-input-list-label-meta').filter({ hasText: /\S/ });
    const diagnostic = widget.locator('input[placeholder]:not([placeholder=""]):not([placeholder^="Loading runtime catalog"]):not([placeholder^="Choose a runtime for future launches"])');
    await provider.or(diagnostic).first().waitFor();
    const rows = widget.locator('.monaco-list-row');
    const entries = [];
    const saved = [];
    let defaultName = '';
    for (const row of await rows.all()) {
      const name = await row.locator('.label-name').first().innerText();
      const description = (await row.locator('.label-description').allInnerTexts()).join('');
      const provider = (await row.locator('.quick-input-list-label-meta').allInnerTexts()).join('');
      if (name === 'Daemon default') defaultName = description;
      else if (provider) entries.push({ name, provider });
      else saved.push({ name, description });
    }
    return { default: defaultName, entries, saved, diagnostic: await widget.getByRole('combobox').getAttribute('placeholder') };
  }

  async select(name: string) {
    const widget = this.page.locator('.quick-input-widget:visible');
    const rows = widget.locator('.monaco-list-row');
    const targets: Locator[] = [];
    for (const row of await rows.all()) {
      if (await row.locator('.label-name').first().innerText() === (name || 'Daemon default')) targets.push(row);
    }
    if (targets.length !== 1) throw new Error('Runtime picker matches for ' + name + ': ' + targets.length);
    await targets[0]!.click();
    await widget.waitFor({ state: 'hidden' });
    await this.catalog();
    const active = widget.locator('.monaco-list-row.focused');
    const observed = await active.locator('.label-name').first().innerText();
    await this.page.keyboard.press('Escape');
    return { name: observed === 'Daemon default' ? '' : observed };
  }

  async reloadRuntimes() {
    await vscode.commands.executeCommand('ferret.reloadRuntimes');
    const catalog = await this.runtimeCatalog();
    if (!catalog.default && /reload runtimes/i.test(catalog.diagnostic ?? '') &&
      !/invalid runtime configuration/i.test(catalog.diagnostic ?? '')) {
      // Older launch errors can fill the visible toasts. The notification center retains the Reload result.
      await vscode.commands.executeCommand('notifications.showList');
      try {
        const busy = this.page.locator('.notifications-center .notification-list-item-message')
          .filter({ hasText: 'Wait for Ferret Run and Debug launches to finish before reloading runtimes.' });
        return { outcome: 'blocked', diagnostic: await busy.innerText(), catalog };
      } finally {
        await vscode.commands.executeCommand('notifications.hideList');
      }
    }
    return { outcome: catalog.default ? 'ready' : 'failed', diagnostic: catalog.diagnostic, catalog };
  }

  async debugFailure() {
    const message = this.page.locator('.notifications-toasts .notification-list-item-message')
      .filter({ hasText: /reload runtimes|runtime.*unavailable/i }).last();
    await message.waitFor();
    return message.innerText();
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
