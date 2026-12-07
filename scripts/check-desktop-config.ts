import { readFile, readdir } from 'node:fs/promises';

// Guard for the Go + Wails desktop shell. The shell, its build script, and the
// Windows builder are plain text, so these checks read them as text instead of
// compiling them. Keep the checks structural: fail on drift, not on formatting.
type Json = Record<string, unknown>;

const packageJsonText = await readText('../package.json');
const packageJson = JSON.parse(packageJsonText) as Json;
const shell = await readText('../desktop/wails/shell.go');
const shellModule = await readText('../desktop/wails/go.mod');
const builder = await readText('../scripts/build-desktop.sh');
const windowsBuilder = await readText('../scripts/build-desktop.ps1');
const entry = await readText('../web/index.html');

const scripts = object(packageJson.scripts, 'package scripts');
const dependencies = object(packageJson.devDependencies, 'package devDependencies');
deny(!/^7\./.test(String(dependencies.typescript)), 'TypeScript 7 must check the web UI');
deny(!entry.includes('<meta name="g0litellama-ui" content="react" />'), 'the desktop entry must use React');
for (const build of [builder, windowsBuilder]) {
  deny(!build.includes('bun run web:build'), 'the desktop builder must build the web UI');
}

for (const name of ['desktop:dev', 'desktop:build', 'desktop:check']) {
  deny(typeof scripts[name] !== 'string' || scripts[name] === '', `missing ${name} script`);
}
equal(scripts['desktop:check'], 'bun run scripts/check-desktop-config.ts', 'desktop check script');
equal(scripts['desktop:build'], 'bash scripts/build-desktop.sh', 'desktop build script');
equal(scripts['desktop:dev'], 'bash run-desktop.sh', 'desktop development script');
for (const [name, value] of Object.entries(scripts)) {
  deny(/tauri|sidecar/i.test(name), `Tauri script survived the Go migration: ${name}`);
  deny(
    typeof value === 'string' && /tauri|sidecar/i.test(value),
    `Tauri or sidecar command survived in script ${name}`,
  );
}
for (const name of Object.keys(dependencies)) {
  deny(/@tauri-apps/i.test(name), `Tauri package dependency must be removed: ${name}`);
}
deny(/@tauri-apps/.test(packageJsonText), '@tauri-apps reappeared in package.json');
for await (const file of walk(new URL('../web/src/', import.meta.url))) {
  const text = await readFile(file, 'utf8');
  deny(/@tauri-apps/.test(text), `@tauri-apps import reappeared in ${decodeURIComponent(file.pathname)}`);
}

// Window geometry is a product decision: 1280x820 initial, 1280x800 minimum.
equal(number(shell, /\bWidth:\s+(\d+)/, 'window Width'), 1280, 'window width');
equal(number(shell, /\bHeight:\s+(\d+)/, 'window Height'), 820, 'window height');
equal(number(shell, /\bMinWidth:\s+(\d+)/, 'window MinWidth'), 1280, 'window min width');
equal(number(shell, /\bMinHeight:\s+(\d+)/, 'window MinHeight'), 800, 'window min height');

for (const label of ['Show', 'Hide', 'Quit']) {
  deny(!shell.includes(`Add("${label}")`), `tray menu item drifted: ${label}`);
}
deny(
  !/SingleInstance:\s*&application\.SingleInstanceOptions/.test(shell),
  'single instance handling is missing from the shell',
);
deny(!/UniqueID:\s*[^,\n]+/.test(shell), 'single instance unique ID is missing');
deny(
  !shell.includes('desktopboot.Run('),
  'the shell must boot the core in-process through desktopboot.Run',
);
deny(/exec\.Command/.test(shell), 'the shell must not spawn a child process with exec.Command');
deny(/"os\/exec"/.test(shell), 'the shell must not import os/exec');
deny(/sidecar/i.test(shell), 'the shell must not reference a sidecar');
deny(
  !shell.includes('"http://127.0.0.1:5173"'),
  'the development origin drifted from the Vite server',
);
deny(
  !shell.includes('"G0LITELLAMA_BACKGROUND_TEST"'),
  'the background test environment hook is missing',
);
deny(
  !shellModule.includes('replace g0litellama => ../..'),
  'the shell module must resolve the root module without a workspace',
);

// The binary name is a contract: internal/appboot resolves
// g0litellama-desktop beside the CLI, inside the app bundle, and on PATH.
deny(
  !builder.includes('g0litellama-desktop'),
  'the build script does not produce the g0litellama-desktop binary',
);
equal(
  tag(builder, 'CFBundleIdentifier'),
  'com.g0litellama.desktop',
  'bundle identifier',
);
equal(tag(builder, 'CFBundleExecutable'), 'g0litellama-desktop', 'bundle executable');
equal(tag(builder, 'CFBundleName'), 'g0liteLLaMa', 'bundle name');
equal(
  tag(builder, 'PATH'),
  '/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin',
  'app environment PATH for Homebrew runtime tools',
);
deny(
  !builder.includes('Contents/MacOS/g0litellama-desktop'),
  'the app bundle shell path drifted',
);
deny(!builder.includes('Contents/MacOS/g0litellama'), 'the app bundle core binary path drifted');
deny(
  !builder.includes('Contents/Resources') || !builder.includes('icon.icns'),
  'the app bundle icon path drifted',
);
deny(!builder.includes('assets/tray-icon.png'), 'the icon fallback source is missing');

const shellBuilds = builder
  .split('\n')
  .filter((line) => line.includes('desktop/wails') && line.includes('go build'));
deny(shellBuilds.length === 0, 'the build script does not build the desktop shell module');
for (const line of shellBuilds) {
  deny(!line.includes('GOWORK=off'), 'GOWORK=off is missing from the shell build command');
  deny(
    !line.includes('-tags production,webassets'),
    `the release shell must disable devtools and embed the web assets it serves: ${line.trim()}`,
  );
  deny(
    !line.includes('g0litellama-desktop'),
    `the shell build output is not named g0litellama-desktop: ${line.trim()}`,
  );
}
deny(
  !builder.includes("-tags webassets"),
  'the bundled core must embed the built web assets',
);

deny(
  !builder.includes('desktop-$target') || !builder.includes('find "$stage" -depth -delete'),
  'shell builder must clean only its target stage',
);
deny(builder.includes('build-release'), 'the desktop builder must not mutate thin CLI releases');
deny(
  !windowsBuilder.includes('g0litellama-desktop') ||
    !/(GOWORK=off|\$env:GOWORK\s*=\s*"off")/.test(windowsBuilder),
  'Windows builder must build the Go shell with GOWORK=off',
);
deny(
  !windowsBuilder.includes('desktop-$Target') || !windowsBuilder.includes('x86_64-pc-windows-msvc'),
  'Windows builder target/stage contract missing',
);

deny(
  !windowsBuilder.includes('go build -tags production,webassets'),
  'Windows release shell must disable devtools and embed the web assets',
);
deny(
  !/go build[^\n]*-ldflags "-H windowsgui"[^\n]*g0litellama-desktop\.exe/.test(windowsBuilder),
  'Windows release shell must use the GUI subsystem',
);
for (const path of ['../build-debug-desktop.sh', '../build-debug-desktop.ps1']) {
  const debugBuilder = await readText(path);
  deny(/go build[^\n]*-tags[^\n]*webassets/.test(debugBuilder),
    'Vite development builds must not require generated web/dist assets');
}

console.log('desktop Go shell config checks passed');

async function readText(relative: string): Promise<string> {
  return readFile(new URL(relative, import.meta.url), 'utf8');
}

async function* walk(url: URL): AsyncGenerator<URL> {
  const entries = await readdir(url, { withFileTypes: true });
  for (const entry of entries) {
    const child = new URL(entry.isDirectory() ? `${entry.name}/` : entry.name, url);
    if (entry.isDirectory()) {
      yield* walk(child);
    } else if (entry.isFile()) {
      yield child;
    }
  }
}

// tag reads one <key>NAME</key><string>value</string> pair from the Info.plist
// heredoc in the build script.
function tag(text: string, name: string): string {
  const match = new RegExp(`<key>${name}</key>\\s*<string>([^<]+)</string>`).exec(text);
  if (match === null) throw new Error(`missing ${name} in the app bundle plist`);
  return match[1];
}

function number(text: string, pattern: RegExp, name: string): number {
  const value = pattern.exec(text)?.[1];
  deny(value === undefined, `missing ${name}`);
  return Number(value);
}

function object(value: unknown, name: string): Json {
  deny(typeof value !== 'object' || value === null || Array.isArray(value), `${name} must be an object`);
  return value as Json;
}

function equal(actual: unknown, expected: unknown, name: string): void {
  deny(actual !== expected, `${name}: got ${JSON.stringify(actual)}, want ${JSON.stringify(expected)}`);
}

function deny(condition: boolean, message: string): asserts condition is false {
  if (condition) throw new Error(message);
}
