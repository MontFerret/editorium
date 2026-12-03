import { createHash } from 'node:crypto';
import { createReadStream, createWriteStream } from 'node:fs';
import { copyFile, mkdir, rename, rm, stat } from 'node:fs/promises';
import { dirname, join } from 'node:path';
import { Readable } from 'node:stream';
import { pipeline } from 'node:stream/promises';
import { pathToFileURL } from 'node:url';
import { readWrapperIdentity, writeOutputs } from '../gradle-dependencies/identity.mjs';
import { acquire, retryAfter, transientGradleFailure } from '../gradle-dependencies/retry.mjs';

export async function verifyDistribution(path, expected) {
  const digest = createHash('sha256');
  for await (const buffer of createReadStream(path)) digest.update(buffer);
  if (digest.digest('hex') !== expected) throw new Error('Gradle distribution SHA-256 checksum mismatch');
}

async function fetchDistribution(url, destination) {
  try {
    const response = await fetch(url, { signal: AbortSignal.timeout(15 * 60_000) });
    if (!response.ok) {
      await response.body?.cancel();
      return {
        ok: false,
        reason: `Gradle distribution: HTTP ${response.status}`,
        transient: [429, 502, 503, 504].includes(response.status),
        retryAfter: retryAfter(response.headers.get('Retry-After')),
      };
    }
    await pipeline(Readable.fromWeb(response.body), createWriteStream(destination));
    return { ok: true };
  } catch (error) {
    const detail = error.cause ?? error;
    const transient = ['TimeoutError', 'AbortError'].includes(detail.name) ||
      ['ETIMEDOUT', 'ECONNRESET', 'ECONNREFUSED', 'EAI_AGAIN', 'UND_ERR_SOCKET', 'UND_ERR_CONNECT_TIMEOUT'].includes(detail.code) ||
      transientGradleFailure(detail.message);
    return { ok: false, reason: error.message, transient };
  }
}

async function prepare({ path, url, sha, wrapperZip }) {
  const start = performance.now();
  let retries = 0;
  let bytes;
  try {
    if (process.env.WRAPPER_CACHE_HIT !== 'true') {
      await mkdir(dirname(path), { recursive: true });
      const temporary = `${path}.part`;
      try {
        const result = await acquire('Gradle distribution', () => fetchDistribution(url, temporary), { onRetry: () => retries++ });
        if (!result.ok) throw new Error(result.reason);
        await verifyDistribution(temporary, sha);
        await rename(temporary, path);
      } finally {
        await rm(temporary, { force: true });
      }
    } else {
      await verifyDistribution(path, sha);
    }
    bytes = (await stat(path)).size;
    if (process.env.WRAPPER_STAGE === 'true') {
      if (!process.env.GRADLE_USER_HOME) throw new Error('Expected an isolated GRADLE_USER_HOME');
      const destination = join(process.env.GRADLE_USER_HOME, wrapperZip);
      await mkdir(dirname(destination), { recursive: true });
      await copyFile(path, destination);
    }
  } finally {
    await writeOutputs({ retries, bytes: bytes ?? '', duration: Math.round(performance.now() - start) });
  }
}

if (import.meta.url === pathToFileURL(process.argv[1]).href) {
  const identity = await readWrapperIdentity();
  if (process.argv[2] === 'identify') {
    await writeOutputs({ key: identity.key, path: identity.path });
  } else if (process.argv[2] === 'prepare') {
    await prepare(identity);
  } else {
    throw new Error('Expected identify or prepare');
  }
}
