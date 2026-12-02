/// <reference lib="dom" />
import type { Locator, Page } from 'playwright-core';
import * as vscode from 'vscode';

export type DebugPane = 'variables' | 'watch';

/** The isolated workbench virtualizes rows. Keep names and depth to scope gestures to the selected subtree. */
export class DebugTree {
  constructor(private readonly page: Page) {}

  rows(pane: DebugPane) { return this.page.locator(`.debug-${pane} .monaco-list-row[aria-level]`); }

  row(pane: DebugPane, name: string) {
    const escaped = name.replace(/[.*+?^$${}()|[\]\\]/g, '\\$&');
    const label = new RegExp(`^\\s*${escaped}(?:\\s*[=:])?\\s*$`);
    return this.rows(pane).filter({
      has: this.page.locator('.name, .expression').filter({ hasText: label }),
    }).first();
  }

  private async rendered(pane: DebugPane) {
    return this.rows(pane).evaluateAll(elements => elements.map(el => {
      const name = el.querySelector('.name, .expression .name')?.textContent ??
        el.querySelector('.scope, .expression, .label-name')?.textContent ?? el.textContent ?? '';
      return { index: Number(el.getAttribute('data-index')), depth: Number(el.getAttribute('aria-level')),
        name: name.replace(/\s*(?:=|:)\s*$/, '').trim(), display: el.querySelector('.value')?.textContent ?? undefined };
    }).sort((a, b) => a.index - b.index));
  }

  // Monaco keeps only a window of its flattened tree in the DOM. Walk it in
  // index order so an identically named row under a sibling cannot match.
  async locate(pane: DebugPane, path: string[]) {
    const stack: string[] = [];
    let last = -1;
    const scan = async () => {
      for (const r of await this.rendered(pane)) {
        // Monaco may retain a focused row outside the scrolling window.
        if (r.index <= last) continue;
        if (r.index !== last + 1) break;
        last = r.index;
        if (r.depth < 1) continue;
        stack.length = r.depth - 1;
        stack.push(r.name);
        if (stack.length === path.length && path.every((part, i) => part === stack[i])) {
          return this.rows(pane).and(this.page.locator(`[data-index="${r.index}"]`));
        }
      }
      return undefined;
    };
    const visible = await scan();
    if (visible) return visible;
    await vscode.commands.executeCommand('list.focusFirst');
    let focus = 0;
    for (let pass = 0; pass < 512; pass++) {
      const found = await scan();
      if (found) return found;
      // Advance within the last observed window to keep the ancestry chain continuous.
      const steps = Math.max(1, Math.min(12, last - focus + 1));
      for (let i = 0; i < steps; i++) await vscode.commands.executeCommand('list.focusDown');
      const current = Number(await this.rows(pane).and(this.page.locator('.focused')).getAttribute('data-index'));
      if (current <= focus) break;
      focus = current;
    }
    throw new Error('Missing native ' + pane + ' path ' + path.join('.') +
      ' among ' + JSON.stringify((await this.rendered(pane)).map(r => [r.index, r.depth, r.name])));
  }

  async open(pane: DebugPane, path: string[]) {
    const row = await this.locate(pane, path);
    if (await row.getAttribute('aria-expanded') === 'false') await row.locator('.monaco-tl-twistie').click();
    return row;
  }

  async collapse(pane: DebugPane, path: string[]) {
    const row = await this.locate(pane, path);
    if (await row.getAttribute('aria-expanded') === 'true') await row.locator('.monaco-tl-twistie').click();
  }

  async value(row: Locator) {
    const value = row.locator('.value').first();
    await value.waitFor();
    return value.innerText();
  }

  async observeVariable(scope: string, name: string) {
    return this.page.locator('.debug-variables .monaco-list').first().evaluateHandle((list, target) => {
      type Row = { name: string; display: string; kind: string };
      const snapshots: { parent: string; rows: Row[] }[] = [];
      let overflow = false;
      const read = () => {
        const result: Row[] = [];
        let group = false, parent = false, summary = '';
        const rows = Array.from(list.querySelectorAll('.monaco-list-row[aria-level]'))
          .sort((a, b) => Number(a.getAttribute('data-index')) - Number(b.getAttribute('data-index')));
        for (const row of rows) {
          const depth = Number(row.getAttribute('aria-level'));
          const label = (row.querySelector('.name, .scope, .label-name')?.textContent ?? row.textContent ?? '')
            .replace(/\s*(?:=|:)\s*$/, '').trim();
          if (depth === 1) { group = label === target.scope; parent = false; }
          if (depth === 2) {
            parent = group && label === target.name;
            if (parent) summary = row.querySelector('.value')?.textContent ?? '';
          }
          const display = row.querySelector('.value')?.textContent;
          if (parent && depth === 3 && display) result.push({ name: label, display, kind: 'value' });
        }
        return { parent: summary, rows: result };
      };
      const sample = () => {
        const rows = read();
        if (rows.parent && JSON.stringify(rows) !== JSON.stringify(snapshots.at(-1))) {
          if (snapshots.length >= 64) overflow = true;
          else snapshots.push(rows);
        }
      };
      const observer = new MutationObserver(sample);
      observer.observe(list, { childList: true, subtree: true, attributes: true, characterData: true });
      sample();
      return { close: () => observer.disconnect(), finish: async () => {
        // Sample after the workbench has processed the forwarded reply and painted.
        await new Promise<void>(resolve => requestAnimationFrame(() => requestAnimationFrame(() => resolve())));
        sample();
        if (overflow) throw new Error('Native Variables observation overflow');
        return { snapshots, final: read() };
      } };
    }, { scope, name });
  }

  async directChildren(pane: DebugPane, parent: Locator) {
    const index = Number(await parent.getAttribute('data-index'));
    const level = Number(await parent.getAttribute('aria-level'));
    return this.childrenAt(pane, index, level);
  }

  async completeChildren(pane: DebugPane, parentIndex: number, parentDepth: number) {
    const children: { name: string; display: string; kind: string }[] = [];
    const focused = this.rows(pane).and(this.page.locator('.focused'));
    let next = parentIndex + 1;
    await vscode.commands.executeCommand('list.focusFirst');
    let focus = Number(await focused.getAttribute('data-index'));
    for (let pass = 0; pass < 512; pass++) {
      for (const row of await this.rendered(pane)) {
        if (row.index < next) continue;
        if (row.index !== next) break;
        if (row.depth <= parentDepth) return children;
        next++;
        if (row.depth !== parentDepth + 1) continue;
        if (row.display === undefined) throw new Error('Native child has no displayed value: ' + row.name);
        children.push({ name: row.name, display: row.display, kind: 'value' });
      }
      const steps = Math.max(1, Math.min(8, next - focus));
      for (let step = 0; step < steps; step++) {
        await vscode.commands.executeCommand('list.focusDown');
      }
      const moved = Number(await focused.getAttribute('data-index'));
      if (moved <= focus) {
        if (focus === next - 1) return children;
        break;
      }
      focus = moved;
    }
    throw new Error('Could not read the complete native ' + pane + ' child list');
  }

  async childrenAt(pane: DebugPane, index: number, level: number) {
    return this.rows(pane).evaluateAll((elements, { index, level }) => {
      const result = [];
      for (const el of elements.sort((a, b) => Number(a.getAttribute('data-index')) - Number(b.getAttribute('data-index')))) {
        const current = Number(el.getAttribute('data-index'));
        const depth = Number(el.getAttribute('aria-level'));
        if (current <= index) continue;
        if (depth <= level) break;
        if (depth !== level + 1) continue;
        const name = el.querySelector('.name')?.textContent?.replace(/\s*(?:=|:)\s*$/, '');
        const value = el.querySelector('.value')?.textContent;
        if (name !== undefined && value !== undefined && value !== null) {
          result.push({ name, display: value, kind: 'value' });
        }
      }
      return result;
    }, { index, level });
  }
}
