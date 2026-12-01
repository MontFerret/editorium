import { cp, lstat, readdir } from 'node:fs/promises';
import { homedir } from 'node:os';
import { basename, join } from 'node:path';

const operation = process.argv[2];
if (!['restore', 'snapshot'].includes(operation) || !process.env.RUNNER_TEMP) {
  throw new Error('Expected a Gradle cache operation and RUNNER_TEMP');
}

const modules = join(process.env.GRADLE_USER_HOME || join(homedir(), '.gradle'), 'caches', 'modules-2');
const snapshot = join(process.env.RUNNER_TEMP, 'editorium-gradle-modules');
const [source, destination] = operation === 'restore' ? [snapshot, modules] : [modules, snapshot];

for (const entry of await readdir(source)) {
  if (entry !== 'files-2.1' && !/^metadata-2\.\d+$/.test(entry)) continue;
  await cp(join(source, entry), join(destination, entry), {
    recursive: true,
    async filter(path) {
      const name = basename(path);
      if (name === 'gc.properties' || name.endsWith('.lock')) return false;
      const info = await lstat(path);
      return info.isDirectory() || info.isFile();
    },
  });
}
