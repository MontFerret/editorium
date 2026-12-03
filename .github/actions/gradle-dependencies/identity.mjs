import { createHash } from 'node:crypto';
import { appendFile, readFile } from 'node:fs/promises';
import { basename, join } from 'node:path';

const root = 'extensions/jetbrains';

function property(content, name) {
  return content.split(/\r?\n/).find((line) => line.startsWith(`${name}=`))?.slice(name.length + 1).trim();
}

export function wrapperIdentity(properties) {
  const url = new URL(property(properties, 'distributionUrl')?.replaceAll('\\:', ':'));
  const sha = property(properties, 'distributionSha256Sum');
  const archive = basename(url.pathname);
  const version = /^gradle-([\w.-]+)-(?:bin|all)\.zip$/.exec(archive)?.[1];
  if (url.protocol !== 'https:' || url.username || url.password || url.search || url.hash || !version || !/^[a-f\d]{64}$/.test(sha)) {
    throw new Error('Expected a versioned HTTPS Gradle distribution and a pinned SHA-256');
  }
  for (const [name, expected] of Object.entries({
    distributionBase: 'GRADLE_USER_HOME',
    distributionPath: 'wrapper/dists',
    zipStoreBase: 'GRADLE_USER_HOME',
    zipStorePath: 'wrapper/dists',
  })) {
    if (property(properties, name) !== expected) throw new Error(`Unsupported Gradle wrapper setting ${name}`);
  }
  const urlID = createHash('sha256').update(url.href).digest('hex');
  // Gradle PathAssembler uses the unsigned MD5 of the distribution URL
  // encoded in base 36. SHA-256 authenticates the archive separately.
  const wrapperDirectory = BigInt(`0x${createHash('md5').update(url.href).digest('hex')}`).toString(36);
  return {
    archive,
    path: `.dist/ci/gradle-wrapper/${urlID}-${sha}.zip`,
    key: `editorium-gradle-wrapper-v1-${urlID}-${sha}`,
    sha,
    url: url.href,
    version,
    wrapperZip: join('wrapper', 'dists', archive.slice(0, -4), wrapperDirectory, archive),
  };
}

export function dependencyIdentity(platform, arch, gradle, fingerprint, buildScript, properties) {
  const installers = [...buildScript.matchAll(/^\s*intellijIdea\("([\w.-]+)"\)\s*$/gm)];
  const ideBuild = property(properties, 'testIdeBuild');
  if (installers.length !== 1 || !/^IU-[\w.-]+$/.test(ideBuild) || !/^[a-f\d]{64}$/.test(fingerprint)) {
    throw new Error('Expected one pinned IntelliJ SDK and a dependency fingerprint');
  }
  const prefix = `editorium-gradle-modules-v2-${platform}-${arch}-${gradle}-`;
  return {
    prefix,
    modules: prefix + fingerprint,
    sdk: `editorium-gradle-intellij-sdk-v1-${platform}-${arch}-${installers[0][1]}-${ideBuild}`,
    'sdk-version': installers[0][1],
  };
}

export function fingerprintForJava(fingerprint, javaRelease) {
  const feature = /^JAVA_VERSION="(\d+)(?:[.+-][^"]*)?"\r?$/m.exec(javaRelease)?.[1];
  if (!feature || !/^[a-f\d]{64}$/.test(fingerprint)) throw new Error('Expected a dependency fingerprint and a JDK release file');
  return createHash('sha256').update(`${feature}:${fingerprint}`).digest('hex');
}

export async function readWrapperIdentity() {
  return wrapperIdentity(await readFile(join(root, 'gradle/wrapper/gradle-wrapper.properties'), 'utf8'));
}

export async function writeOutputs(values) {
  if (!process.env.GITHUB_OUTPUT) return;
  const lines = Object.entries(values).map(([name, value]) => `${name}=${value}\n`);
  await appendFile(process.env.GITHUB_OUTPUT, lines.join(''));
}

export async function writeDependencyIdentity() {
  const [wrapper, script, properties, javaRelease] = await Promise.all([
    readWrapperIdentity(),
    readFile(join(root, 'build.gradle.kts'), 'utf8'),
    readFile(join(root, 'gradle.properties'), 'utf8'),
    readFile(join(process.env.JAVA_HOME, 'release'), 'utf8'),
  ]);
  const { RUNNER_OS, RUNNER_ARCH, GRADLE_FINGERPRINT } = process.env;
  const fingerprint = fingerprintForJava(GRADLE_FINGERPRINT, javaRelease);
  await writeOutputs(dependencyIdentity(RUNNER_OS, RUNNER_ARCH, wrapper.version, fingerprint, script, properties));
}
