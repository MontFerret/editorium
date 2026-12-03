import { cp, lstat, mkdir, readdir, readFile, stat } from 'node:fs/promises';
import { basename, dirname, isAbsolute, join, relative, sep } from 'node:path';
import { pathToFileURL } from 'node:url';
import { writeOutputs } from './identity.mjs';

const archiveSuffix = /\.(?:zip|dmg|sit|tar\.gz)$/i;
const installerGroups = new Set(['idea', 'go', 'py', 'webstorm', 'CLion', 'rider', 'rubymine', 'datagrip']);
const budgetBytes = 8_000_000_000;

async function copyTree(source, dest, include = () => true) {
  let bytes = 0;
  await cp(source, dest, {
    recursive: true,
    async filter(path) {
      const name = basename(path);
      if (name === 'gc.properties' || name.endsWith('.lock') || !include(relative(source, path))) return false;
      const info = await lstat(path);
      if (info.isFile()) bytes += info.size;
      return info.isDirectory() || info.isFile();
    },
  });
  return bytes;
}

export async function copyDependencySnapshot(source, dest) {
  let bytes = 0;
  const modules = join(source, 'modules-2');
  for (const entry of await readdir(modules)) {
    if (entry !== 'files-2.1' && !/^metadata-2\.\d+$/.test(entry)) continue;
    bytes += await copyTree(join(modules, entry), join(dest, 'modules-2', entry), (path) => {
      if (entry !== 'files-2.1') return true;
      const [group] = path.split(sep);
      return !(installerGroups.has(group) && archiveSuffix.test(path));
    });
  }
  const releases = join(source, 'productReleases');
  if (await stat(releases).then((info) => info.isDirectory(), missingDirectory)) {
    bytes += await copyTree(releases, join(dest, 'productReleases'), (path) => !path || /^[a-f\d]{64}\.json$/.test(path));
  }
  return bytes;
}

function missingDirectory(error) {
  if (error.code === 'ENOENT') return false;
  throw error;
}

async function copySDK(source, dest, selectedVersion, selectedFile) {
  const group = join('modules-2', 'files-2.1', 'idea', 'idea', selectedVersion);
  async function install(remainder) {
    const parts = remainder.split(sep);
    if (parts.length !== 2 || !/^[a-f\d]{40}$/.test(parts[0]) || !archiveSuffix.test(parts[1])) {
      throw new Error('Unexpected IntelliJ SDK cache artifact path');
    }
    const target = join(dest, group, remainder);
    const origin = join(source, group, remainder);
    if (!(await lstat(origin)).isFile()) throw new Error('Expected a regular IntelliJ SDK archive');
    await mkdir(dirname(target), { recursive: true });
    await cp(origin, target);
    return (await stat(target)).size;
  }
  if (selectedFile) {
    const remainder = relative(join(source, group), selectedFile);
    if (isAbsolute(remainder) || remainder.startsWith('..')) {
      throw new Error('The resolved primary IntelliJ SDK is outside its Gradle module cache');
    }
    return install(remainder);
  }
  const groups = join(source, group);
  const hashDirs = await readdir(groups, { withFileTypes: true });
  if (hashDirs.length !== 1 || !hashDirs[0].isDirectory()) throw new Error('Expected one IntelliJ SDK checksum directory');
  const files = await readdir(join(groups, hashDirs[0].name));
  if (files.length !== 1) throw new Error('Expected one IntelliJ SDK cache archive');
  return install(join(hashDirs[0].name, files[0]));
}

export function fitsSDKBudget(usage, archive) {
  return Number.isSafeInteger(usage) && usage >= 0 && Number.isSafeInteger(archive) && archive > 0 &&
    usage + archive + 1024 * 1024 <= budgetBytes;
}

async function checkBudget() {
  const { GITHUB_API_URL, GITHUB_REPOSITORY, GH_TOKEN, SDK_BYTES } = process.env;
  let usage;
  try {
    const response = await fetch(`${GITHUB_API_URL}/repos/${GITHUB_REPOSITORY}/actions/cache/usage`, {
      headers: { Authorization: `Bearer ${GH_TOKEN}`, Accept: 'application/vnd.github+json' },
      signal: AbortSignal.timeout(20_000),
    });
    if (!response.ok) throw new Error(`GitHub cache usage returned HTTP ${response.status}`);
    usage = (await response.json()).active_caches_size_in_bytes;
  } catch (error) {
    console.warn(`Unable to measure repository cache usage: ${error.message}`);
  }
  await writeOutputs({ fits: fitsSDKBudget(usage, Number(SDK_BYTES)), usage: usage ?? '' });
}

async function run(operation) {
  if (operation === 'budget') return checkBudget();
  const { GRADLE_USER_HOME, RUNNER_TEMP, SDK_VERSION, EDITORIUM_GRADLE_CI_SDK_FILE } = process.env;
  const live = join(GRADLE_USER_HOME, 'caches');
  const productReleases = join('extensions', 'jetbrains', '.intellijPlatform', 'productReleases');
  const moduleSnapshot = join(RUNNER_TEMP, 'editorium-gradle-modules');
  const sdkSnapshot = join(RUNNER_TEMP, 'editorium-gradle-intellij-sdk');
  switch (operation) {
    case 'restore-modules': {
      const bytes = await copyDependencySnapshot(moduleSnapshot, live);
      const releases = join(live, 'productReleases');
      if (await stat(releases).then((info) => info.isDirectory(), missingDirectory)) {
        await copyTree(releases, productReleases);
      }
      return writeOutputs({ bytes });
    }
    case 'snapshot-modules':
      if (await stat(productReleases).then((info) => info.isDirectory(), missingDirectory)) {
        await copyTree(productReleases, join(live, 'productReleases'));
      }
      return writeOutputs({ bytes: await copyDependencySnapshot(live, moduleSnapshot) });
    case 'restore-sdk':
      return writeOutputs({ bytes: await copySDK(sdkSnapshot, live, SDK_VERSION) });
    case 'snapshot-sdk':
      return writeOutputs({ bytes: await copySDK(live, sdkSnapshot, SDK_VERSION, await readFile(EDITORIUM_GRADLE_CI_SDK_FILE, 'utf8')) });
    default:
      throw new Error(`Unexpected Gradle cache operation: ${operation}`);
  }
}

if (import.meta.url === pathToFileURL(process.argv[1]).href) await run(process.argv[2]);
