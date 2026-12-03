import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { access, mkdir, mkdtemp, readFile, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { dirname, join, sep } from 'node:path';
import { test } from 'node:test';
import { verifyDistribution } from '../gradle-wrapper/wrapper.mjs';
import { dependencyIdentity, fingerprintForJava, wrapperIdentity } from './identity.mjs';
import { prepareDependencies } from './prepare.mjs';
import { acquire, retryAfter, transientGradleFailure } from './retry.mjs';
import { copyDependencySnapshot, fitsSDKBudget } from './snapshot.mjs';

const installer = 'intellijIdea("2026.2.0.1")';
const ideBuild = 'testIdeBuild=IU-262.8665.337';
const fingerprint = 'a'.repeat(64);
const wrapperProperties = `distributionBase=GRADLE_USER_HOME
distributionPath=wrapper/dists
distributionSha256Sum=${fingerprint}
distributionUrl=https\\://services.gradle.org/distributions/gradle-9.7.1-bin.zip
zipStoreBase=GRADLE_USER_HOME
zipStorePath=wrapper/dists`;

test('Gradle module fallback is limited by schema, runner and Gradle version', () => {
  const key = (os, arch, version, pin) => dependencyIdentity(os, arch, version, pin, installer, ideBuild);
  const original = key('Linux', 'X64', '9.7.1', fingerprint);
  const changed = key('Linux', 'X64', '9.7.1', 'b'.repeat(64));
  assert.notEqual(original.modules, changed.modules);
  assert.equal(original.prefix, changed.prefix);
  assert.equal(original.sdk, changed.sdk);
  assert.ok(original.modules.startsWith(changed.prefix));
  assert.notEqual(original.prefix, key('Linux', 'ARM64', '9.7.1', fingerprint).prefix);
  assert.notEqual(original.prefix, key('Windows', 'X64', '9.7.1', fingerprint).prefix);
  assert.notEqual(original.prefix, key('Linux', 'X64', '9.7.2', fingerprint).prefix);
});

test('wrapper archive key follows the distribution URL and checksum', () => {
  const selected = wrapperIdentity(wrapperProperties);
  assert.equal(selected.wrapperZip, ['wrapper', 'dists', 'gradle-9.7.1-bin', '1w1c7tv4s851m17nbqdsro2tv', 'gradle-9.7.1-bin.zip'].join(sep));
  assert.notEqual(selected.key, wrapperIdentity(wrapperProperties.replace(selected.sha, '0'.repeat(64))).key);
  assert.notEqual(selected.key, wrapperIdentity(wrapperProperties.replace('services.gradle.org', 'gradle.example.org')).key);
  assert.throws(() => wrapperIdentity(wrapperProperties.replace(selected.sha, 'bad')), /pinned SHA-256/);
});

test('the Java feature version invalidates Gradle resolution while patch versions share the key', () => {
  const version25 = fingerprintForJava(fingerprint, 'JAVA_VERSION="25.0.4.1"');
  assert.equal(fingerprintForJava(fingerprint, 'JAVA_VERSION="25.0.5"\r\n'), version25);
  assert.notEqual(fingerprintForJava(fingerprint, 'JAVA_VERSION="26"'), version25);
});

test('the original wrapper ZIP must match the pin before staging', async (t) => {
  const dir = await temporaryDirectory(t);
  const path = join(dir, 'archive');
  const good = 'original test bytes';
  const sha = createHash('sha256').update(good).digest('hex');
  await writeFile(path, good);
  await verifyDistribution(path, sha);
  await writeFile(path, 'different bytes');
  await assert.rejects(verifyDistribution(path, sha), /SHA-256 checksum mismatch/);
});

test('snapshots only copy reusable module files and product metadata', async (t) => {
  const dir = await temporaryDirectory(t);
  const source = join(dir, 'source');
  const target = join(dir, 'target');
  const included = [
    'modules-2/files-2.1/org.example/sample/1/checksum/plugin.jar',
    'modules-2/metadata-2.123/module-metadata.bin',
    `productReleases/${fingerprint}.json`,
  ];
  const excluded = [
    'modules-2/files-2.1/idea/idea/2026.2.0.1/checksum/primary.zip',
    'modules-2/files-2.1/idea/idea/2026.3/checksum/verifier.tar.gz',
    'modules-2/files-2.1/go/goland/2026.3/checksum/verifier.dmg',
    'modules-2/metadata-2.123/state.lock',
    'modules-2/files-2.1/gc.properties',
    'transforms/compiled.jar',
    'init.d/private.gradle',
    'sandbox/state.xml',
  ];
  for (const file of [...included, ...excluded]) {
    const path = join(source, file);
    await mkdir(dirname(path), { recursive: true });
    await writeFile(path, 'x');
  }
  assert.equal(await copyDependencySnapshot(source, target), included.length);
  for (const file of included) assert.equal(await readFile(join(target, file), 'utf8'), 'x');
  for (const file of excluded) await assert.rejects(access(join(target, file)), { code: 'ENOENT' });
  assert.ok(fitsSDKBudget(5_000_000_000, 1_500_000_000));
  assert.equal(fitsSDKBudget(7_000_000_000, 1_500_000_000), false);
  assert.equal(fitsSDKBudget(undefined, 1_500_000_000), false);
});

test('Gradle retries recognized temporary failures with bounded delay', async () => {
  for (const failure of ['429', '502', '503', '504']) {
    assert.ok(transientGradleFailure(`Could not GET resource. Received status code ${failure} from server`));
  }
  assert.ok(transientGradleFailure('Caused by: java.net.SocketTimeoutException: Read timed out'));
  assert.equal(transientGradleFailure('Received status code 429\nCould not find org.example:missing:1.'), false);
  assert.equal(transientGradleFailure('Received status code 503\nDependency verification failed'), false);
  assert.equal(transientGradleFailure('Received status code 429\nReceived status code 401 from server'), false);
  assert.equal(retryAfter('Thu, 03 Dec 2026 08:00:05 GMT', Date.parse('Thu, 03 Dec 2026 08:00:00 GMT')), 5000);
  const waits = [];
  let attempts = 0;
  await acquire('test', async () => {
    attempts++;
    return { ok: false, transient: true, retryAfter: attempts === 1 ? 5000 : 0 };
  }, { random: () => 0.5, wait: async (ms) => waits.push(ms), report: () => {} });
  assert.equal(attempts, 3);
  assert.deepEqual(waits, [5000, 4500]);
  assert.equal((await acquire('test', async () => ({ ok: false, transient: true, retryAfter: 61_000 }),
    { wait: () => assert.fail('must not exceed the retry budget'), report: () => {} })).ok, false);
});

test('a warm or complete compatible snapshot stays offline', async () => {
  const calls = [];
  let evidence;
  await prepareDependencies('baseline', async (task, offline) => {
    calls.push([task, offline]);
    return { ok: true, downloads: 0 };
  }, {}, async (value) => { evidence = value; });
  assert.deepEqual(calls, [['prepareCiDependencies', true]]);
  assert.equal(evidence.ready, true);
  assert.equal(evidence.online, false);
});

test('a cache miss must resolve online and then prove offline completeness', async () => {
  for (const complete of [true, false]) {
    const calls = [];
    const miss = { ok: false, downloads: 0, log: 'No cached version of org.example:example:1 available for offline mode.' };
    let evidence;
    const result = prepareDependencies('baseline', async (_, offline) => {
      calls.push(offline);
      return !offline || complete && calls.length === 3 ? { ok: true, downloads: Number(!offline) } : miss;
    }, {}, async (value) => { evidence = value; });
    if (complete) await result;
    else await assert.rejects(result, /dependencies still unavailable offline/);
    assert.deepEqual(calls, [true, false, true]);
    assert.equal(evidence.ready, complete);
    assert.equal(evidence.online, true);
  }
});

test('an empty plugin cache gets one online resolution before permanent plugin errors surface', async () => {
  const calls = [];
  const offlineLog = `Plugin [id: 'org.example', version: '1'] was not found in any of the following sources:
- Gradle Core Plugins (plugin is not in 'org.gradle' namespace)
- Plugin Repositories (could not resolve plugin artifact 'org.example:example:1')`;
  await assert.rejects(prepareDependencies('baseline', async (_, offline) => {
    calls.push(offline);
    return { ok: false, downloads: 0, log: offlineLog, transient: transientGradleFailure(offlineLog) };
  }, {}, async () => {}), /online preparation failed/);
  assert.deepEqual(calls, [true, false]);
});

async function temporaryDirectory(t) {
  const directory = await mkdtemp(join(tmpdir(), 'editorium-ci-cache-'));
  t.after(() => rm(directory, { recursive: true, force: true }));
  return directory;
}
