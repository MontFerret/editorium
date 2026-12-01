import { defineConfig } from '@vscode/test-cli';
import { mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const conformanceWorkspace = process.env.EDITORIUM_WORKSPACE;
const profileRoot = conformanceWorkspace
  ? join(dirname(conformanceWorkspace), 'vscode-profile')
  : mkdtempSync(join(tmpdir(), 'ferret-vscode-test-'));
const testWorkspace = fileURLToPath(
  new URL('./test/fixtures/multi-root.code-workspace', import.meta.url),
);
const vscodeVersion = '1.95.0';

if (!conformanceWorkspace) {
  process.on('exit', () => rmSync(profileRoot, { recursive: true, force: true }));
}

const launchArgs = [
  `--user-data-dir=${join(profileRoot, 'user-data')}`,
  `--extensions-dir=${join(profileRoot, 'extensions')}`,
  '--disable-workspace-trust',
  testWorkspace,
];

export default defineConfig([
  ...(process.env.EDITORIUM_WORKSPACE ? [{
    label: 'conformance',
    files: 'out/conformance/**/*.test.js',
    version: vscodeVersion,
    env: { FERRET_TEST_USER_DATA: join(profileRoot, 'user-data') },
    launchArgs: [...launchArgs.slice(0, -1), '--remote-debugging-port=0', process.env.EDITORIUM_WORKSPACE],
    mocha: { ui: 'tdd', timeout: 180_000 },
  }] : []),
  {
    label: 'unit',
    files: 'out/test/**/*.test.js',
    version: vscodeVersion,
    launchArgs,
    mocha: {
      ui: 'tdd',
      timeout: 20_000,
    },
  },
  {
    label: 'integration',
    env: { FERRET_TEST_USER_DATA: join(profileRoot, 'user-data') },
    files: 'out/integration/**/*.test.js',
    version: vscodeVersion,
    launchArgs: [...launchArgs, '--remote-debugging-port=0'],
    mocha: {
      ui: 'tdd',
      timeout: 60_000,
    },
  },
]);
