import { spawnSync } from 'node:child_process';
import { setTimeout } from 'node:timers/promises';

const proxyError = /:\s+(?:408|429|5\d\d) [^\r\n]*$|i\/o timeout|TLS handshake timeout|context deadline exceeded|connection (?:reset|refused)|unexpected EOF/im;

const modules = ['tools/editorium'];
if (process.env.PREFETCH_WIRE_FIXTURE === 'true') modules.push('fixtures/wire-host');
if (process.env.PREFETCH_VIM_BRIDGE === 'true') modules.push('extensions/vim/bridge');

for (const module of modules) {
  for (let attempt = 1; ; attempt++) {
    const result = spawnSync('go', ['-C', module, 'mod', 'download', '-json'], {
      encoding: 'utf8',
      timeout: 180_000,
      maxBuffer: 8 * 1024 * 1024,
    });
    if (result.status === 0) break;

    // go mod download streams one top-level JSON value per module.
    const output = result.stdout?.trim();
    const failures = output && !result.error
      ? output.split(/\r?\n(?=\{)/).map((entry) => JSON.parse(entry).Error).filter(Boolean)
      : [];
    const diagnostics = failures.length ? failures : (result.stderr ?? '').trim().split(/\r?\n/).filter(Boolean);
    const transient = result.error?.code === 'ETIMEDOUT' ||
      (diagnostics.length > 0 && diagnostics.every((line) => proxyError.test(line)));

    if (attempt === 3 || !transient) {
      throw new Error(`go mod download failed in ${module}\n${diagnostics.join('\n')}`, { cause: result.error });
    }
    console.warn(`Retrying module downloads in ${module} after attempt ${attempt}\n${diagnostics.join('\n')}`);
    await setTimeout(1000 * 2 ** (attempt - 1));
  }
}
