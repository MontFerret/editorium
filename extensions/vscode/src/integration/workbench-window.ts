import { readFile } from 'node:fs/promises';
import { join } from 'node:path';
import { chromium } from 'playwright-core';

export async function connectWorkbench(profile: string) {
  const port = (await readFile(join(profile, 'DevToolsActivePort'), 'utf8')).split('\n')[0];
  const browser = await chromium.connectOverCDP('http://127.0.0.1:' + port, { timeout: 10000 });
  const page = browser.contexts().flatMap(context => context.pages()).find(candidate => candidate.url().includes('workbench'));
  if (!page) {
    await browser.close();
    throw new Error('Missing isolated VS Code workbench renderer');
  }
  return { browser, page };
}
