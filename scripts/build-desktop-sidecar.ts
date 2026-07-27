import { chmod, mkdir, open, stat } from 'node:fs/promises';
import { resolve } from 'node:path';

const root = resolve(import.meta.dir, '..');
let target = process.env.TAURI_ENV_TARGET_TRIPLE?.trim() ?? '';
if (target === '') {
  const rustc = Bun.spawnSync(['rustc', '-vV'], { cwd: root });
  if (rustc.exitCode !== 0) fail('could not run rustc to determine the host target');
  target = rustc.stdout.toString().match(/^host:\s+(\S+)$/m)?.[1] ?? '';
}

const mapped = mapTarget(target);
try {
  await stat(resolve(root, 'web/dist/index.html'));
} catch {
  fail('web/dist is missing; run bun run web:build first');
}

const outputDir = resolve(root, 'desktop/src-tauri/binaries');
const output = resolve(outputDir, `g0litellama-${target}${mapped.extension}`);
await mkdir(outputDir, { recursive: true });
const build = Bun.spawnSync(
  ['go', 'build', '-tags', 'webassets', '-trimpath', '-o', output, './cmd/g0litellama'],
  { cwd: root, env: { ...process.env, GOOS: mapped.goos, GOARCH: mapped.goarch, CGO_ENABLED: '0' }, stdout: 'inherit', stderr: 'inherit' },
);
if (build.exitCode !== 0) fail(`Go sidecar build failed for ${target}`);
if (mapped.goos !== 'windows') await chmod(output, 0o755);
const handle = await open(output, 'r');
const magic = Buffer.alloc(4);
await handle.read(magic, 0, magic.length, 0);
await handle.close();
const valid = mapped.goos === 'windows'
  ? magic.subarray(0, 2).equals(Buffer.from('MZ'))
  : mapped.goos === 'linux'
    ? magic.equals(Buffer.from([0x7f, 0x45, 0x4c, 0x46]))
    : ['cffaedfe', 'feedfacf'].includes(magic.toString('hex'));
if (!valid) fail(`sidecar format does not match ${target}`);
console.log(output);

function mapTarget(value: string): { goos: string; goarch: string; extension: string } {
  if (value === 'aarch64-apple-darwin') return { goos: 'darwin', goarch: 'arm64', extension: '' };
  if (value === 'x86_64-apple-darwin') return { goos: 'darwin', goarch: 'amd64', extension: '' };
  if (/^aarch64-pc-windows-/.test(value)) return { goos: 'windows', goarch: 'arm64', extension: '.exe' };
  if (/^x86_64-pc-windows-/.test(value)) return { goos: 'windows', goarch: 'amd64', extension: '.exe' };
  if (/^aarch64-unknown-linux-/.test(value)) return { goos: 'linux', goarch: 'arm64', extension: '' };
  if (/^x86_64-unknown-linux-/.test(value)) return { goos: 'linux', goarch: 'amd64', extension: '' };
  fail(`unsupported desktop target triple: ${value}`);
}

function fail(message: string): never {
  console.error(message);
  process.exit(1);
}
