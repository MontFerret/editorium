import { spawn, spawnSync } from 'node:child_process';
import { pathToFileURL } from 'node:url';
import { writeOutputs } from './identity.mjs';
import { acquire, offlineCacheMiss, retryAfter, transientGradleFailure } from './retry.mjs';

const tasks = {
  baseline: 'prepareCiDependencies',
  signing: 'prepareCiSigningDependencies',
  verifier: 'prepareCiVerifierIdes',
};

async function gradle(task, offline) {
  const argumentsForGradle = ['--no-daemon', '--no-build-cache', '--no-configuration-cache', '--console=plain',
    '--info', '--max-workers=2', '-Porg.jetbrains.intellij.platform.selfUpdateCheck=false', task];
  if (offline) argumentsForGradle.push('--offline');
  const windows = process.platform === 'win32';
  const child = spawn(windows ? 'cmd.exe' : './gradlew',
    windows ? ['/d', '/c', 'gradlew.bat', ...argumentsForGradle] : argumentsForGradle,
    { cwd: 'extensions/jetbrains', stdio: ['ignore', 'pipe', 'pipe'], detached: !windows });
  let log = '';
  for (const [stream, destination] of [[child.stdout, process.stdout], [child.stderr, process.stderr]]) {
    stream.setEncoding('utf8');
    stream.on('data', (chunk) => {
      destination.write(chunk);
      log = (log + chunk).slice(-8 * 1024 * 1024);
    });
  }
  let timedOut = false;
  const timer = setTimeout(() => {
    timedOut = true;
    if (windows) {
      spawnSync('taskkill', ['/pid', String(child.pid), '/t', '/f'], { timeout: 5000 });
      child.kill();
    } else {
      try {
        process.kill(-child.pid, 'SIGKILL');
      } catch (error) {
        if (error.code !== 'ESRCH') throw error;
      }
    }
  }, 15 * 60_000);
  try {
    const status = await new Promise((resolve, reject) => {
      child.on('close', resolve);
      child.on('error', reject);
    });
    const delayHeader = /^.*\bRetry-After:\s*(.+)$/im.exec(log)?.[1]?.trim();
    return {
      ok: status === 0 && !timedOut,
      log,
      transient: !timedOut && transientGradleFailure(log),
      retryAfter: retryAfter(delayHeader),
      downloads: (log.match(/^\s*Downloading\s+https?:\/\//gim) ?? []).length,
      timedOut,
    };
  } finally {
    clearTimeout(timer);
  }
}

export async function prepareDependencies(profile, run = gradle, retryOptions = {}, report = writeOutputs) {
  const task = tasks[profile];
  if (!task) throw new Error(`Unknown Gradle preparation profile ${profile}`);
  const start = performance.now();
  let online = false;
  let retries = 0;
  let downloads = 0;
  let ready = false;
  async function runTask(offline) {
    const result = await run(task, offline);
    downloads += result.downloads;
    if (result.timedOut) throw new Error(`${task} exceeded the 15-minute attempt limit`);
    return result;
  }
  try {
    const offlineProbe = await runTask(true);
    if (!offlineProbe.ok) {
      if (!offlineCacheMiss(offlineProbe.log)) throw new Error(`${task}: offline preparation failed`);
      online = true;
      const result = await acquire(task, () => runTask(false), { ...retryOptions, onRetry: () => retries++ });
      if (!result.ok) throw new Error(`${task}: online preparation failed`);
      if (!(await runTask(true)).ok) throw new Error(`${task}: dependencies still unavailable offline`);
    }
    ready = true;
  } finally {
    await report({ profile, online, retries, downloads, ready, duration: Math.round(performance.now() - start) });
  }
}

if (import.meta.url === pathToFileURL(process.argv[1]).href) await prepareDependencies(process.argv[2]);
