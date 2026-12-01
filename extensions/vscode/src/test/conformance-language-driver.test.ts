import * as assert from 'node:assert/strict';
import { mkdir, mkdtemp, readFile, realpath, rm, symlink, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join, relative, isAbsolute, sep } from 'node:path';
import * as vscode from 'vscode';
import { LanguageDriver } from '../conformance/language-driver';
import { discardTestDocument } from './language-configuration-readiness';

interface Snapshot {
  handle: string;
  path: string;
  uri: string;
  revision: string;
  language: string;
  text: string;
  dirty: boolean;
  target?: { path: string; position: { line: number; column: number } };
}

suite('Conformance language document paths', () => {
  let root: string;
  let previousWorkspace: string | undefined;
  let driver: LanguageDriver;
  let providers: vscode.Disposable[];

  setup(async () => {
    previousWorkspace = process.env.EDITORIUM_WORKSPACE;
    root = await realpath(await mkdtemp(join(tmpdir(), 'editorium-language-path-')));
    process.env.EDITORIUM_WORKSPACE = root;
    providers = [];
    driver = new LanguageDriver({
      pid: 0,
      async transition() { throw new Error('Unexpected server transition'); },
      async closing() {},
      async diagnostics() { return []; },
    }, {
      async languageFailure() { throw new Error('Unexpected server failure'); },
      async acceptSuggestion() { throw new Error('Unexpected completion acceptance'); },
      async close() {},
    });
  });

  teardown(async () => {
    try {
      for (const provider of providers) provider.dispose();
      for (const document of vscode.workspace.textDocuments) {
        const rel = relative(root, document.uri.fsPath);
        if (document.uri.scheme === 'file' && rel && rel !== '..'
          && !rel.startsWith('..' + sep) && !isAbsolute(rel)) {
          await discardTestDocument(document);
        }
      }
      await driver.close();
    } finally {
      if (previousWorkspace === undefined) delete process.env.EDITORIUM_WORKSPACE;
      else process.env.EDITORIUM_WORKSPACE = previousWorkspace;
      // Windows editor watchers can release directory handles after tabs close.
      await rm(root, { recursive: true, force: true, maxRetries: 5, retryDelay: 100 });
    }
  });

  async function open(path: string, method = 'document.open'): Promise<Snapshot> {
    return await driver.dispatch(method, { path }) as Snapshot;
  }

  async function observe(method: string, document: Snapshot, params: Record<string, unknown> = {}): Promise<Snapshot> {
    return await driver.dispatch(method, {
      handle: document.handle, revision: document.revision, ...params,
    }) as Snapshot;
  }

  function assertIdentity(actual: Snapshot, expected: Snapshot) {
    assert.equal(actual.path, expected.path);
    assert.equal(actual.uri, expected.uri);
    assert.equal(actual.handle, expected.handle);
    assert.equal(actual.language, expected.language);
    assert.match(actual.revision, /^\d+$/u);
  }

  test('keeps canonical identity through edits, saving, closure and reopening', async () => {
    const path = join(root, 'document.txt');
    await writeFile(path, 'original');
    const initial = await open(path);
    assert.equal(initial.path, await realpath(path));
    assert.equal(initial.uri, vscode.Uri.file(path).toString());
    assert.equal(initial.text, 'original');
    assert.equal(initial.dirty, false);
    if (process.platform === 'win32' && /^[A-Za-z]:/u.test(path)) {
      assert.match(vscode.Uri.file(path).fsPath, /^[a-z]:/u);
      assert.match(initial.path, /^[A-Z]:/u);
    }

    const read = await observe('document.read', initial);
    assert.deepEqual(read, initial);
    const edited = await observe('document.edit', read, { text: 'changed' });
    assertIdentity(edited, initial);
    assert.notEqual(edited.revision, initial.revision);
    assert.equal(edited.text, 'changed');
    assert.equal(edited.dirty, true);
    assert.equal(await readFile(path, 'utf8'), 'original');

    const saved = await observe('document.save', edited);
    assertIdentity(saved, initial);
    assert.equal(saved.dirty, false);
    assert.equal(await readFile(path, 'utf8'), 'changed');
    assert.deepEqual(await observe('document.close', saved), saved);
    await assert.rejects(observe('document.read', saved), /Expired document/u);

    const reopened = await open(path);
    assert.equal(reopened.path, initial.path);
    assert.equal(reopened.uri, initial.uri);
    assert.equal(reopened.text, 'changed');
    assert.notEqual(reopened.handle, initial.handle);

    const createdPath = join(root, 'nested', 'created.txt');
    const created = await open(createdPath, 'document.create');
    assert.equal(created.path, await realpath(createdPath));
    assert.equal(created.uri, vscode.Uri.file(createdPath).toString());
    assert.equal(created.text, '');
  });

  test('resolves a directory alias while retaining the editor URI', async () => {
    const directory = join(root, 'actual');
    const alias = join(root, 'alias');
    await mkdir(directory);
    await writeFile(join(directory, 'document.txt'), 'original');
    await symlink(directory, alias, process.platform === 'win32' ? 'junction' : 'dir');
    const path = join(alias, 'document.txt');
    const opened = await open(path);
    assert.equal(opened.path, await realpath(path));
    assert.equal(opened.uri, vscode.Uri.file(path).toString());
    assert.notEqual(opened.path, vscode.Uri.file(path).fsPath);
    assert.deepEqual(await observe('document.read', opened), opened);
  });

  for (const shape of ['Location', 'LocationLink'] as const) {
    test(`canonicalizes a ${shape} definition target and preserves its position`, async () => {
      const source = join(root, 'source.txt');
      const directory = join(root, 'definitions');
      const alias = join(root, 'alias');
      await mkdir(directory);
      await writeFile(source, 'symbol');
      await writeFile(join(directory, 'target.txt'), 'declaration');
      await symlink(directory, alias, process.platform === 'win32' ? 'junction' : 'dir');
      const target = vscode.Uri.file(join(alias, 'target.txt'));
      const selection = new vscode.Range(0, 2, 0, 5);
      providers.push(vscode.languages.registerDefinitionProvider({ scheme: 'file', language: 'plaintext' }, {
        provideDefinition() {
          return shape === 'Location'
            ? [new vscode.Location(target, selection)]
            : [{ targetUri: target, targetRange: new vscode.Range(0, 0, 0, 11), targetSelectionRange: selection }];
        },
      }));
      const opened = await open(source);
      const result = await observe('definition', opened, { position: { line: 0, column: 0 } });
      assertIdentity(result, opened);
      assert.equal(result.revision, opened.revision);
      assert.deepEqual(result.target, {
        path: await realpath(target.fsPath), position: { line: 0, column: 2 },
      });
    });
  }

  test('preserves a snapshot when there is no definition', async () => {
    const path = join(root, 'source.txt');
    await writeFile(path, 'symbol');
    providers.push(vscode.languages.registerDefinitionProvider({ scheme: 'file', language: 'plaintext' }, {
      provideDefinition() { return []; },
    }));
    const opened = await open(path);
    assert.deepEqual(await observe('definition', opened, { position: { line: 0, column: 0 } }), opened);
    const diagnostics = await observe('diagnostics', opened);
    assert.deepEqual(diagnostics, { ...opened, diagnostics: [] });
  });

  test('reports a missing definition file instead of returning an unresolved path', async () => {
    const path = join(root, 'source.txt');
    await writeFile(path, 'symbol');
    providers.push(vscode.languages.registerDefinitionProvider({ scheme: 'file', language: 'plaintext' }, {
      provideDefinition() {
        return [new vscode.Location(vscode.Uri.file(join(root, 'missing.txt')), new vscode.Position(0, 0))];
      },
    }));
    const opened = await open(path);
    await assert.rejects(
      observe('definition', opened, { position: { line: 0, column: 0 } }),
      { code: 'ENOENT' },
    );
  });
});
