// Keeps the specs on the fixture-style API they were written against
// (`test`, `test.use`, `expect(locator).toBeVisible()`, sync terminal input and
// `getViewableBuffer()`) while running on @microsoft/tui-test 0.1+, which is an
// async library without its own runner. bun:test is the runner.
//
// Every terminal call goes through one promise chain, so fire-and-forget input
// stays ordered. The screen snapshot behind `getViewableBuffer()` refreshes on
// that chain after each locator assertion and on a short poll, which matches
// the old in-process xterm buffer that also updated asynchronously. The
// xterm.js backend is deliberate: alacritty stores a literal tab in cells the
// renderer skips with HT, so "draft one" can read back as "draft\tone".
import { describe, expect as valueExpect, test as bunTest } from "bun:test";
import path from "node:path";
import { TuiTest } from "@microsoft/tui-test";
import { defaultShell } from "@microsoft/tui-test/test";

type Options = { columns?: number; rows?: number; env?: Record<string, string> };
type Fixtures = { terminal: Terminal };
type Hook = (fixtures: Fixtures) => unknown;

const EXPECT_TIMEOUT = 10_000;
const TEST_TIMEOUT = 120_000;
const POLL_MS = 50;
const TRACE_DIR = path.resolve(import.meta.dir, "../../tui-traces");

export const Key = {
  Enter: "Enter",
  Escape: "Escape",
  Home: "Home",
  PageDown: "PageDown",
  PageUp: "PageUp",
} as const;

export const MouseKey = { Left: "left", Right: "right", Middle: "middle" } as const;

type Frame = { options: Options; before: Hook[]; after: Hook[] };
const frames: Frame[] = [{ options: {}, before: [], after: [] }];

function current(): Frame {
  return frames[frames.length - 1];
}

class TextLocator {
  constructor(
    readonly terminal: Terminal,
    readonly locator: ReturnType<TuiTest["getByText"]>,
  ) {}
}

class Terminal {
  #client: TuiTest;
  #chain: Promise<unknown> = Promise.resolve();
  #error: unknown;
  #rows: string[][] = [];
  #open = true;
  #cols: number;
  #height: number;

  constructor(client: TuiTest, cols: number, rows: number) {
    this.#client = client;
    this.#cols = cols;
    this.#height = rows;
    void this.#poll();
  }

  #enqueue<T>(op: () => Promise<T>): Promise<T> {
    const next = this.#chain.then(op);
    this.#chain = next.catch((err) => {
      this.#error ??= err;
    });
    return next;
  }

  async #poll() {
    while (this.#open) {
      await this.refresh().catch(() => {});
      await Bun.sleep(POLL_MS);
    }
  }

  async refresh() {
    const text = await this.#enqueue(() => this.#client.text());
    const lines = text.split("\n");
    this.#rows = Array.from({ length: this.#height }, (_, y) => {
      const cells = [...(lines[y] ?? "")];
      while (cells.length < this.#cols) cells.push(" ");
      return cells;
    });
  }

  async settle() {
    await this.#chain;
    if (this.#error) throw this.#error;
  }

  async close(failed: boolean) {
    this.#open = false;
    await this.#chain;
    await this.#client.close({ failed }).catch(() => this.#client.closeQuiet());
  }

  getByText(text: string, options: { strict?: boolean } = {}) {
    const base = this.#client.getByText(text);
    return new TextLocator(this, options.strict === false ? base.any() : base.unique());
  }

  getViewableBuffer(): string[][] {
    return this.#rows;
  }

  write(data: string) {
    void this.#enqueue(() => this.#client.write(data));
  }

  submit(text: string) {
    void this.#enqueue(() => this.#client.submit(text));
  }

  keyPress(key: string, modifiers: { ctrl?: boolean; alt?: boolean; shift?: boolean } = {}) {
    const prefix = [modifiers.ctrl && "Ctrl+", modifiers.alt && "Alt+", modifiers.shift && "Shift+"]
      .filter(Boolean)
      .join("");
    void this.#enqueue(() => this.#client.press(prefix + key));
  }

  keyDown(count = 1) {
    void this.#enqueue(() => this.#client.press(...Array(count).fill("Down")));
  }

  keyCtrlC() {
    void this.#enqueue(() => this.#client.press("Ctrl+C"));
  }

  mousePress(x: number, y: number, options: { button?: "left" | "right" | "middle" } = {}) {
    void this.#enqueue(() => this.#client.mouse.click(x, y, options));
  }

  mouseDown(x: number, y: number) {
    void this.#enqueue(() => this.#client.mouse.down(x, y));
  }

  mouseUp(x: number, y: number) {
    void this.#enqueue(() => this.#client.mouse.up(x, y));
  }
}

async function assertLocator(target: TextLocator, not: boolean) {
  await target.terminal.settle();
  await target.locator.expect({ not, timeout: EXPECT_TIMEOUT });
  await target.terminal.refresh();
}

export function expect(value: unknown) {
  if (value instanceof TextLocator) {
    return {
      toBeVisible: () => assertLocator(value, false),
      not: { toBeVisible: () => assertLocator(value, true) },
    };
  }
  return valueExpect(value);
}

function register(name: string, body: (fixtures: Fixtures) => Promise<unknown> | unknown) {
  const options = Object.assign({}, ...frames.map((frame) => frame.options)) as Options;
  options.env = Object.assign({}, ...frames.map((frame) => frame.options.env ?? {}));
  const before = frames.flatMap((frame) => frame.before);
  const after = frames.flatMap((frame) => frame.after);
  bunTest(
    name,
    async () => {
      const cols = options.columns ?? 80;
      const rows = options.rows ?? 30;
      const client = TuiTest.ephemeral("g0litellama", {
        backend: "xtermjs",
        trace: { mode: "on-failure", directory: TRACE_DIR },
      });
      await client.open({ shell: defaultShell, cols, rows, cwd: process.cwd(), env: options.env });
      const terminal = new Terminal(client, cols, rows);
      let failed = true;
      try {
        for (const hook of before) await hook({ terminal });
        await body({ terminal });
        for (const hook of after) await hook({ terminal });
        await terminal.settle();
        failed = false;
      } finally {
        await terminal.close(failed);
      }
    },
    { timeout: TEST_TIMEOUT, retry: process.env.CI ? 2 : 0 },
  );
}

export const test = Object.assign(register, {
  use(options: Options) {
    Object.assign(current().options, options);
  },
  beforeEach(hook: Hook) {
    current().before.push(hook);
  },
  afterEach(hook: Hook) {
    current().after.push(hook);
  },
  describe(name: string, body: () => void) {
    describe(name, () => {
      frames.push({ options: {}, before: [], after: [] });
      try {
        body();
      } finally {
        frames.pop();
      }
    });
  },
});
