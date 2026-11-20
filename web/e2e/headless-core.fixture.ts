import { execFile, spawn } from 'node:child_process';
import { randomBytes } from 'node:crypto';
import { once } from 'node:events';
import { mkdtemp, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { createInterface } from 'node:readline';
import { fileURLToPath } from 'node:url';
import { promisify } from 'node:util';

import { expect, test as base, type Locator, type Page } from '@playwright/test';

const repo = fileURLToPath(new URL('../../', import.meta.url));
const windows = process.platform === 'win32';
const targetOS = windows ? 'windows' : process.platform;
const targetArch = process.arch === 'x64' ? 'amd64' : process.arch;
export const prefix = '/g0litellama/v1';
const account = `${prefix}/account`;
const releaseBuildTimeout = 600_000;

type Credentials = { username: string; password: string };
type AccountCommand = (args: string[], input?: string) => Promise<string>;

export function randomPassword(): string {
  return randomBytes(32).toString('base64url');
}

type ReleaseUI = 'svelte' | 'react';
interface Core {
  origin: string;
  home: string;
  credentials: Credentials;
  accountCommand: AccountCommand;
  stop(): Promise<void>;
  restart(ui?: ReleaseUI): Promise<void>;
}

export const test = base.extend<object, { core: Core; releaseUI: ReleaseUI }>({
  releaseUI: ['svelte', { scope: 'worker', option: true }],
  core: [async ({ releaseUI }, use) => {
    const home = await mkdtemp(join(tmpdir(), 'g0litellama-headless-e2e-'));
    let stopCurrentCore: (() => Promise<void>) | undefined;
    const stop = async () => {
      const stopCore = stopCurrentCore;
      stopCurrentCore = undefined;
      await stopCore?.();
    };
    try {
      const executables = new Map<ReleaseUI, string>();
      async function releaseExecutable(ui: ReleaseUI): Promise<string> {
        const built = executables.get(ui);
        if (built) return built;
        const existingRelease = ui === releaseUI
          ? process.env.G0LITELLAMA_E2E_RELEASE_DIR
          : process.env.G0LITELLAMA_E2E_SVELTE_RELEASE_DIR;
        const release = existingRelease ? resolve(repo, existingRelease) : join(home, `release-${ui}`);
        if (!existingRelease) {
          const command = windows ? 'powershell.exe' : 'bash';
          const args = windows
            ? ['-NoProfile', '-File', 'scripts/build-release.ps1', '-OutDir', release]
            : ['scripts/build-release.sh', release];
          const env = { ...process.env };
          if (ui === 'react') env.G0LITELLAMA_UI = 'next';
          else delete env.G0LITELLAMA_UI;
          await promisify(execFile)(command, args, { cwd: repo, env, timeout: releaseBuildTimeout });
        }
        const executable = join(release, `g0litellama-${targetOS}-${targetArch}`, windows ? 'g0litellama.exe' : 'g0litellama');
        executables.set(ui, executable);
        return executable;
      }

      const env = {
        ...process.env,
        HOME: home,
        USERPROFILE: home,
        G0LITELLAMA_HOME: '',
        G0LITELLAMA_DB_PATH: '',
        LLAMA_RUNTIME_ROOT: '',
        LITERT_LM_DIR: '',
        LLAMA_CACHE: '',
        RUNTIME_BACKEND_CONFIG: '',
        UV_CACHE_DIR: join(home, 'uv-cache'),
        HF_TOKEN: '',
        HUGGING_FACE_HUB_TOKEN: '',
        G0LITELLAMA_EMIT_READINESS: '1',
      };
      const executable = await releaseExecutable(releaseUI);
      const accountCommand: AccountCommand = async (args, input) => {
        const command = spawn(executable, args, { cwd: home, env, stdio: ['pipe', 'pipe', 'ignore'] });
        const commandClosed = once(command, 'close');
        let output = '';
        command.stdout.setEncoding('utf8').on('data', (chunk: string) => { output += chunk; });
        command.stdin.on('error', () => {});
        command.stdin.end(input);
        const [code] = await commandClosed;
        expect(code, `fixture ${args.join(' ')}`).toBe(0);
        return output.trim();
      };
      const credentials = { username: 'browser-operator', password: randomPassword() };
      await accountCommand(['set-password'], `${credentials.username}\n${credentials.password}\n`);
      expect(await accountCommand(['account']) === credentials.username, 'fixture account command prints the username').toBe(true);

      async function start(executable: string, addr: string): Promise<string> {
        const core = spawn(executable, [`-addr=${addr}`, '-launch-runtime=false'], {
          cwd: home,
          env,
          stdio: ['ignore', 'pipe', 'inherit'],
        });
        const closed = once(core, 'close');
        const stdout = createInterface({ input: core.stdout });
        stopCurrentCore = async () => {
          stdout.close();
          core.kill('SIGTERM');
          await closed;
        };
        const { baseURL } = await Promise.race([
          once(stdout, 'line', { signal: AbortSignal.timeout(30_000) })
            .then(([line]) => JSON.parse(line) as { baseURL: string }),
          closed.then(([code, signal]) => { throw new Error(`Release core exited before readiness (${signal ?? code})`); }),
        ]);
        return baseURL;
      }

      const origin = await start(executable, '127.0.0.1:0');
      const restart = async (ui = releaseUI) => {
        await stop();
        expect(await start(await releaseExecutable(ui), new URL(origin).host)).toBe(origin);
      };
      await use({ origin, home, credentials, accountCommand, stop, restart });
    } finally {
      try {
        await stop();
      } finally {
        await rm(home, { recursive: true, force: true });
      }
    }
  }, { scope: 'worker', timeout: releaseBuildTimeout + 30_000 }],
});

test.beforeAll(() => {
  // Playwright failure snapshots can include a revealed key.
  process.env.PLAYWRIGHT_NO_COPY_PROMPT = '1';
});

export async function loginCookie(origin: string, credentials: Credentials): Promise<string> {
  const response = await fetch(`${origin}${account}/login`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(credentials),
  });
  expect(response.status, 'fixture login').toBe(204);
  const cookie = response.headers.get('set-cookie')?.split(';', 1)[0];
  if (!cookie?.startsWith('g0litellama_session=')) throw new Error('Fixture login did not issue a session cookie');
  return cookie;
}

export async function seedBrowserSession(page: Page, origin: string, credentials: Credentials) {
  const cookie = await loginCookie(origin, credentials);
  await page.context().addCookies([{
    name: 'g0litellama_session',
    value: cookie.slice('g0litellama_session='.length),
    url: `${origin}/`,
    httpOnly: true,
    sameSite: 'Strict',
  }]);
}

export async function fillPassword(field: Locator, value: string) {
  // Locator.fill can include its value in Playwright diagnostics.
  await field.evaluate((node, password) => {
    const input = node as HTMLInputElement;
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')?.set?.call(input, password);
    input.dispatchEvent(new Event('input', { bubbles: true }));
  }, value);
}

export async function submitLogin(page: Page, origin: string, credentials: Credentials): Promise<number> {
  await page.getByLabel('Username', { exact: true }).fill(credentials.username);
  await fillPassword(page.getByLabel('Password', { exact: true }), credentials.password);
  const result = page.waitForResponse((response) => response.url() === `${origin}${account}/login` && response.request().method() === 'POST');
  await page.getByRole('button', { name: 'Sign in', exact: true }).click();
  return (await result).status();
}
