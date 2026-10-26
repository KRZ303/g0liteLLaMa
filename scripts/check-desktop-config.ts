import { readFile, stat } from 'node:fs/promises';

type Json = Record<string, unknown>;

const packageJson = await readJson('../package.json');
const tauri = await readJson('../desktop/src-tauri/tauri.conf.json');
const capability = await readJson('../desktop/src-tauri/capabilities/main.json');
const appPermissions = await readText('../desktop/src-tauri/permissions/desktop.toml');
const cargo = await readText('../desktop/src-tauri/Cargo.toml');
const nativeBridge = await readText('../web/src/lib/native.ts');
const appAdapter = await readText('../desktop/src-tauri/src/app.rs');
const buildScript = await readText('../desktop/src-tauri/build.rs');
const sidecarBuilder = await readText('../scripts/build-desktop-sidecar.ts');
const shellBuilder = await readText('../scripts/build-desktop.sh');
const windowsBuilder = await readText('../scripts/build-desktop.ps1');
const productionAdapter = appAdapter.split('#[cfg(test)]', 1)[0];

const scripts = object(packageJson.scripts, 'package scripts');
const dependencies = object(packageJson.devDependencies, 'package devDependencies');
const expectedPackages: Record<string, string> = {
  '@tauri-apps/api': '2.12.4',
  '@tauri-apps/cli': '2.12.4',
};
for (const [name, version] of Object.entries(expectedPackages)) {
  equal(dependencies[name], version, `${name} pin`);
}
for (const name of Object.keys(dependencies)) {
  deny(
    /(?:shell|filesystem|plugin-fs|plugin-http|plugin-opener|plugin-process)/i.test(name),
    `renderer dependency is outside the approved bridge: ${name}`,
  );
}
for (const script of ['desktop', 'desktop:dev', 'desktop:build', 'desktop:check']) {
  deny(typeof scripts[script] !== 'string' || scripts[script] === '', `missing ${script} script`);
}
equal(scripts['desktop:prepare'], 'bun run web:build && bun run scripts/build-desktop-sidecar.ts', 'cross-platform desktop prepare script');

const cargoVersion = cargo.match(/^version\s*=\s*"([^"]+)"/m)?.[1];
equal(tauri.version, cargoVersion, 'Tauri/Cargo version synchronization');

for (const pin of [
  'tauri = { version = "=2.12.5"',
  'tauri-build = { version = "=2.7.4"',
  'tauri-plugin-dialog = "=2.8.3"',
  'tauri-plugin-shell = "=2.5.0"',
  'tauri-plugin-single-instance = "=2.5.4"',
  'serde = { version = "=1.0.229"',
  'serde_json = "=1.0.154"',
  'sysinfo = { version = "=0.39.6", default-features = false, features = ["system"] }',
  'tokio = { version = "=1.54.1"',
  'url = "=2.5.8"',
]) {
  deny(!cargo.includes(pin), `Cargo pin drifted: ${pin}`);
}
for (const forbidden of ['tauri-plugin-fs', 'tauri-plugin-http', 'tauri-plugin-opener']) {
  deny(cargo.includes(forbidden), `forbidden Rust plugin: ${forbidden}`);
}

equal(tauri.identifier, 'com.g0litellama.desktop', 'provisional identifier');
const build = object(tauri.build, 'Tauri build config');
equal(build.frontendDist, '../../web/dist', 'frontendDist');
equal(build.devUrl, 'http://127.0.0.1:5173', 'devUrl');
equal(build.beforeBuildCommand, 'bun run desktop:prepare', 'cross-platform build handoff');
const app = object(tauri.app, 'Tauri app config');
const windows = array(app.windows, 'Tauri windows');
equal(windows.length, 1, 'window count');
const mainWindow = object(windows[0], 'main window');
equal(mainWindow.label, 'main', 'window label');
equal(mainWindow.visible, false, 'bootstrap visibility');
deny(mainWindow.decorations === false, 'native window decorations must remain enabled');
const security = object(app.security, 'Tauri security');
const csp = String(security.csp ?? '');
deny(!csp.includes("default-src 'self'"), 'strict default CSP missing');
deny(csp.includes("'unsafe-eval'") || csp.includes('https:') || csp.includes('http:*'), 'CSP is too broad');
deny(/script-src[^;]*'unsafe-inline'/.test(csp), 'production script CSP allows inline scripts');
const devCsp = String(security.devCsp ?? '');
deny(!/script-src[^;]*'unsafe-inline'/.test(devCsp), 'debug script CSP must permit the MCP helper');
deny(devCsp.includes("'unsafe-eval'") || devCsp.includes('https:') || devCsp.includes('http:*'), 'debug CSP is too broad');
const bundle = object(tauri.bundle, 'Tauri bundle');
equal(JSON.stringify(bundle.externalBin), JSON.stringify(['binaries/g0litellama']), 'externalBin');
const expectedIcons = ['icons/32x32.png', 'icons/128x128.png', 'icons/128x128@2x.png', 'icons/icon.icns', 'icons/icon.ico'];
equal(JSON.stringify(bundle.icon), JSON.stringify(expectedIcons), 'platform icon set');
for (const icon of expectedIcons) {
  const info = await stat(new URL(`../desktop/src-tauri/${icon}`, import.meta.url));
  deny(!info.isFile() || info.size === 0, `missing generated icon: ${icon}`);
}
const identity = await stat(new URL('../desktop/src-tauri/icons/g0-mark.svg', import.meta.url));
deny(!identity.isFile() || identity.size === 0, 'original vector identity is missing');

equal(capability.identifier, 'main', 'capability identifier');
equal(JSON.stringify(capability.windows), JSON.stringify(['main']), 'capability window scope');
const remote = object(capability.remote, 'remote capability');
equal(JSON.stringify(remote.urls), JSON.stringify(['http://127.0.0.1:*/*']), 'remote URL scope');
const permissions = array(capability.permissions, 'capability permissions').map(String);
equal(
  JSON.stringify(permissions),
  JSON.stringify(['core:default', 'desktop-bridge', 'mcp-bridge:default']),
  'renderer permissions',
);

const approvedCommands = ['select_directory', 'retry_desktop_service', 'quit_application'];
for (const command of approvedCommands) deny(!appPermissions.includes(`"${command}"`), `command permission missing: ${command}`);
for (const command of approvedCommands) deny(!nativeBridge.includes(`'${command}'`), `bridge command missing: ${command}`);
for (const forbidden of ['shell', 'filesystem', 'readFile', 'writeFile', 'process', 'fetch(', 'http://', 'https://']) {
  deny(nativeBridge.includes(forbidden), `native bridge exposes forbidden surface: ${forbidden}`);
}
deny(!productionAdapter.includes('.sidecar("g0litellama")'), 'adapter must launch only the packaged sidecar');
deny(!productionAdapter.includes('"--desktop-service"'), 'desktop-service argument missing');
deny(!productionAdapter.includes('"--desktop-dev-origin"'), 'debug desktop origin argument missing');
for (const command of approvedCommands) deny(!productionAdapter.includes(`fn ${command}`), `Rust command missing: ${command}`);
deny(!productionAdapter.includes('assert_trusted_window'), 'runtime window/origin guard missing');
deny(productionAdapter.includes('async_runtime::block_on'), 'Quit must not block inside the async runtime');
deny(!buildScript.includes('g0litellama-{target}'), 'Rust-only sidecar path must follow Tauri target naming');
for (const target of ['aarch64-apple-darwin', 'x86_64-apple-darwin', 'x86_64-pc-windows-', 'x86_64-unknown-linux-']) {
  deny(!sidecarBuilder.includes(target), `sidecar target mapping missing: ${target}`);
}
deny(!shellBuilder.includes('desktop-$target') || !shellBuilder.includes("find \"$stage\" -depth -delete"), 'shell builder must clean only its target stage');
deny(!windowsBuilder.includes('desktop-$Target') || !windowsBuilder.includes('x86_64-pc-windows-msvc'), 'Windows builder target/stage contract missing');
deny(shellBuilder.includes('build-release') || windowsBuilder.includes('build-release'), 'desktop builders must not mutate thin CLI releases');

console.log('desktop config/capability/bridge checks passed');

async function readText(relative: string): Promise<string> {
  return readFile(new URL(relative, import.meta.url), 'utf8');
}

async function readJson(relative: string): Promise<Json> {
  return JSON.parse(await readText(relative)) as Json;
}

function object(value: unknown, name: string): Json {
  deny(typeof value !== 'object' || value === null || Array.isArray(value), `${name} must be an object`);
  return value as Json;
}

function array(value: unknown, name: string): unknown[] {
  deny(!Array.isArray(value), `${name} must be an array`);
  return value as unknown[];
}

function equal(actual: unknown, expected: unknown, name: string): void {
  deny(actual !== expected, `${name}: got ${JSON.stringify(actual)}, want ${JSON.stringify(expected)}`);
}

function deny(condition: boolean, message: string): asserts condition is false {
  if (condition) throw new Error(message);
}
