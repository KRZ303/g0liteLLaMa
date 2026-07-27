// Rendered specs for the shipped two-process topology: the core runs as its own
// process, so a spec can own it, kill it, and observe how the TUI reacts.
import { expect, Key, test } from "@microsoft/tui-test";
import { spawn } from "node:child_process";
import { existsSync, mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";

test.use({
  columns: 149,
  rows: 40,
});

// The runner is started from tests/tui, where `bun run test:tui` has already
// built the fixture binary.
const testsTuiDir = process.cwd();
const fixtureBinary = path.join(testsTuiDir, ".bin", "g0litellama-tui-fixture");

type HarnessCore = {
  baseURL: string;
  kill: () => void;
  alive: () => boolean;
};

// startHarnessCore runs the fixture core as a process this spec owns, not the
// TUI. The TUI attaches to it with --connect and must never terminate it.
async function startHarnessCore(): Promise<HarnessCore> {
  if (!existsSync(fixtureBinary)) {
    throw new Error(`fixture binary not found at ${fixtureBinary}; run 'bun run test:tui'`);
  }
  const child = spawn(fixtureBinary, ["-headless", "-addr", "127.0.0.1:0"], {
    cwd: testsTuiDir,
    stdio: ["ignore", "pipe", "inherit"],
  });

  const baseURL = await new Promise<string>((resolve, reject) => {
    let buffered = "";
    const timer = setTimeout(() => reject(new Error("core readiness timed out")), 30_000);
    child.stdout.setEncoding("utf8");
    child.stdout.on("data", (chunk: string) => {
      buffered += chunk;
      const newline = buffered.indexOf("\n");
      if (newline < 0) return;
      clearTimeout(timer);
      try {
        const record = JSON.parse(buffered.slice(0, newline));
        if (record.protocolVersion !== 1 || !record.baseURL) {
          reject(new Error(`unexpected readiness record: ${buffered.slice(0, newline)}`));
          return;
        }
        resolve(record.baseURL);
      } catch (err) {
        reject(err as Error);
      }
    });
    child.on("error", (err) => {
      clearTimeout(timer);
      reject(err);
    });
    child.on("exit", () => {
      clearTimeout(timer);
      reject(new Error("core exited before emitting readiness"));
    });
  });

  let exited = false;
  child.on("exit", () => {
    exited = true;
  });

  return {
    baseURL,
    kill: () => {
      if (!exited) child.kill("SIGKILL");
    },
    alive: () => !exited,
  };
}

async function coreHealthStatus(baseURL: string): Promise<number> {
  const response = await fetch(`${baseURL}/g0litellama/v1/health`);
  return response.status;
}

// pauseCore makes the core stop responding without killing it: in-flight
// requests (including the event stream the banner follows) are cancelled, and
// new ones stall for delayMs before being refused. The stall is what keeps
// `reconnecting` on screen long enough to assert before it escalates to `lost`.
async function pauseCore(baseURL: string, delayMs = 2500): Promise<void> {
  const response = await fetch(`${baseURL}/fixture/control/pause?delayMs=${delayMs}`);
  if (!response.ok) throw new Error(`pause control failed: ${response.status}`);
}

async function resumeCore(baseURL: string): Promise<void> {
  const response = await fetch(`${baseURL}/fixture/control/resume`);
  if (!response.ok) throw new Error(`resume control failed: ${response.status}`);
}

function terminalRows(terminal): string[] {
  return terminal.getViewableBuffer().map((row) => row.join(""));
}

function findText(terminal, text: string): { x: number; y: number } | undefined {
  const hit = terminalRows(terminal)
    .map((line, y) => ({ line, x: line.indexOf(text), y }))
    .find((row) => row.x >= 0);
  return hit && { x: hit.x, y: hit.y };
}

// waitForReadinessRecord polls the file a core the TUI owns publishes. The TUI
// keeps that child's stdout to itself, so the file is how a spec learns the
// child's pid.
async function waitForReadinessRecord(file: string): Promise<{ pid: number; baseURL: string }> {
  const deadline = Date.now() + 60_000;
  while (Date.now() < deadline) {
    try {
      const record = JSON.parse(readFileSync(file, "utf8"));
      if (record.protocolVersion === 1 && record.pid > 0 && record.baseURL) {
        return { pid: record.pid, baseURL: record.baseURL };
      }
    } catch {
      // not written yet
    }
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
  throw new Error(`owned core never published readiness to ${file}`);
}

function processAlive(pid: number): boolean {
  try {
    process.kill(pid, 0);
    return true;
  } catch {
    return false;
  }
}

// createRunner walks the Launch Wizard so the chat workspace has a runner to
// target, matching the main suite's chat setup.
async function createRunner(terminal, runnerID: string) {
  await expect(terminal.getByText("Wizard", { strict: false })).toBeVisible();
  terminal.keyPress("3");
  await expect(terminal.getByText("START", { strict: false })).toBeVisible();
  terminal.keyPress(Key.Enter);
  await expect(terminal.getByText("Runners Overview", { strict: false })).toBeVisible();
  await expect(terminal.getByText(runnerID, { strict: false })).toBeVisible();
}

// openChat drives the rendered chat tab by keyboard, matching the main suite.
async function openChat(terminal) {
  await expect(terminal.getByText("Chat", { strict: false })).toBeVisible();
  terminal.keyPress("5");
  await expect(terminal.getByText("/v1/chat/completions", { strict: false })).toBeVisible();
}

// sendChatPrompt types a prompt and submits it, the same path the chat suite
// uses.
async function sendChatPrompt(terminal, prompt: string) {
  terminal.write(prompt);
  await expect(terminal.getByText(prompt, { strict: false })).toBeVisible();
  terminal.keyPress(Key.Enter);
}

test("killing the attached core drives the connection banner to lost", async ({ terminal }) => {
  const core = await startHarnessCore();
  try {
    terminal.submit(`./.bin/g0litellama-tui-fixture --connect ${core.baseURL}`);
    await expect(terminal.getByText("[connect] connected", { strict: false })).toBeVisible();

    core.kill();

    await expect(terminal.getByText("[connect] lost", { strict: false })).toBeVisible();
    await expect(terminal.getByText("core unreachable", { strict: false })).toBeVisible();
  } finally {
    terminal.keyCtrlC();
    core.kill();
  }
});

test("attached core survives the TUI exit", async ({ terminal }) => {
  const core = await startHarnessCore();
  try {
    terminal.submit(
      `./.bin/g0litellama-tui-fixture --connect ${core.baseURL} && echo FIXTURE_EXITED_OK`,
    );
    await expect(terminal.getByText("[connect] connected", { strict: false })).toBeVisible();

    terminal.keyCtrlC();
    await expect(terminal.getByText("FIXTURE_EXITED_OK", { strict: false })).toBeVisible();

    expect(core.alive()).toBe(true);
    expect(await coreHealthStatus(core.baseURL)).toBe(200);
  } finally {
    core.kill();
  }
});

// Degraded-path coverage: every connection state the TUI can reach is proven in
// the rendered terminal, not only in Model.Update tests.

test("core that stops responding renders reconnecting, then lost, then recovers", async ({
  terminal,
}) => {
  const core = await startHarnessCore();
  try {
    terminal.submit(`./.bin/g0litellama-tui-fixture --connect ${core.baseURL}`);
    await expect(terminal.getByText("[connect] connected", { strict: false })).toBeVisible();

    // The core keeps running and keeps its address; it just stops answering.
    await pauseCore(core.baseURL);

    await expect(terminal.getByText("[connect] reconnecting", { strict: false })).toBeVisible();
    await expect(terminal.getByText("[connect] lost", { strict: false })).toBeVisible();

    await resumeCore(core.baseURL);

    // Recovery waits out the client's reconnect backoff, which has grown while
    // the core was unreachable.
    await expect(terminal.getByText("[connect] connected", { strict: false })).toBeVisible({
      timeout: 60_000,
    });
    expect(await coreHealthStatus(core.baseURL)).toBe(200);
  } finally {
    terminal.keyCtrlC();
    core.kill();
  }
});

test("owned core death prints exit diagnostics after the alt-screen tears down", async ({
  terminal,
}) => {
  const readyDir = mkdtempSync(path.join(tmpdir(), "g0litellama-owned-core-"));
  const readyFile = path.join(readyDir, "core-ready.json");
  let corePID = 0;
  try {
    // No --connect: the TUI owns its core child, and the readiness file is how
    // this spec learns which process to kill.
    terminal.submit(
      `G0LITELLAMA_TUI_FIXTURE_READY_FILE=${readyFile} ./.bin/g0litellama-tui-fixture`,
    );
    await expect(terminal.getByText("[sidecar] connected", { strict: false })).toBeVisible();

    const record = await waitForReadinessRecord(readyFile);
    corePID = record.pid;
    process.kill(corePID, "SIGKILL");

    // The diagnostics are printed by the TUI process after Bubble Tea restores
    // the primary screen, so they land in the terminal itself.
    await expect(terminal.getByText("core process exited", { strict: false })).toBeVisible();
    await expect(terminal.getByText("signal: killed", { strict: false })).toBeVisible();

    // The alt-screen is gone: the rendered TUI chrome is no longer on screen.
    if (findText(terminal, "◆ g0liteLLaMa")) {
      throw new Error("diagnostics printed while the alt-screen was still up");
    }
    if (findText(terminal, "[sidecar]")) {
      throw new Error("connection banner still rendered after the TUI exited");
    }
  } finally {
    if (corePID > 0 && processAlive(corePID)) process.kill(corePID, "SIGKILL");
    terminal.keyCtrlC();
    rmSync(readyDir, { recursive: true, force: true });
  }
});

test("attached TUI survives a dropped remote and never terminates it", async ({ terminal }) => {
  const core = await startHarnessCore();
  try {
    terminal.submit(`./.bin/g0litellama-tui-fixture --connect ${core.baseURL}`);
    await expect(terminal.getByText("[connect] connected", { strict: false })).toBeVisible();

    await pauseCore(core.baseURL);
    await expect(terminal.getByText("[connect] lost", { strict: false })).toBeVisible();

    // Still rendering, so the TUI did not quit when the remote dropped.
    await expect(terminal.getByText("◆ g0liteLLaMa", { strict: false })).toBeVisible();
    await expect(terminal.getByText("Runners", { strict: false })).toBeVisible();

    // The remote was never signalled: it is still the same live process.
    await resumeCore(core.baseURL);
    expect(core.alive()).toBe(true);
    expect(await coreHealthStatus(core.baseURL)).toBe(200);

    // And it is still driving a usable TUI.
    terminal.keyPress("6");
    await expect(terminal.getByText("Runners Overview", { strict: false })).toBeVisible();

    terminal.keyCtrlC();
    expect(core.alive()).toBe(true);
    expect(await coreHealthStatus(core.baseURL)).toBe(200);
  } finally {
    terminal.keyCtrlC();
    core.kill();
  }
});

test("core API error surfaces without escalating the connection banner", async ({ terminal }) => {
  try {
    terminal.submit("./.bin/g0litellama-tui-fixture");
    await expect(terminal.getByText("[sidecar] connected", { strict: false })).toBeVisible();

    await createRunner(terminal, "LR-M-1");
    await openChat(terminal);
    await sendChatPrompt(terminal, "FAIL_ME please");

    // The core answers the chat request with an API error.
    await expect(terminal.getByText("chat response 502", { strict: false })).toBeVisible();
    await expect(terminal.getByText("runner upstream unavailable", { strict: false })).toBeVisible();
    await expect(terminal.getByText("chat prompt failed", { strict: false })).toBeVisible();

    // The connection itself never degraded.
    await expect(terminal.getByText("[sidecar] connected", { strict: false })).toBeVisible();
    for (const escalation of ["[sidecar] reconnecting", "[sidecar] lost", "core unreachable"]) {
      if (findText(terminal, escalation)) {
        throw new Error(`API error escalated the connection banner: ${escalation}`);
      }
    }
  } finally {
    terminal.keyCtrlC();
  }
});

test("full-width notice stays on one header row and does not shift the panels", async ({
  terminal,
}) => {
  try {
    terminal.submit("./.bin/g0litellama-tui-fixture");
    await expect(terminal.getByText("[sidecar] connected", { strict: false })).toBeVisible();

    await createRunner(terminal, "LR-M-1");
    await openChat(terminal);

    // Wait for every anchor to be on screen before measuring, so the baseline
    // is a fully painted chat workspace.
    await expect(terminal.getByText("Sessions:", { strict: false })).toBeVisible();
    await expect(terminal.getByText("Ready. Input your prompt", { strict: false })).toBeVisible();
    await expect(terminal.getByText("[Install]", { strict: false })).toBeVisible();

    const before = terminalRows(terminal);
    const beforeSessions = before.findIndex((line) => line.includes("Sessions:"));
    const beforeComposer = before.findIndex((line) => line.includes("Ready. Input your prompt"));
    const beforeActionBar = before.findIndex((line) => line.includes("[Install]"));
    expect(beforeSessions).toBeGreaterThan(0);
    expect(beforeComposer).toBeGreaterThan(0);
    expect(beforeActionBar).toBeGreaterThan(0);

    await sendChatPrompt(terminal, "FAIL_ME please");
    await expect(terminal.getByText("chat prompt failed", { strict: false })).toBeVisible();

    const after = terminalRows(terminal);
    const noticeRows = after
      .map((line, y) => ({ line, y }))
      .filter((row) => row.line.includes("chat prompt failed"));

    // One row only: the notice shares the single header row with the rest of the
    // header segments instead of wrapping onto a second one.
    expect(noticeRows).toHaveLength(1);
    expect(noticeRows[0].line).toContain("Viewport:");
    expect(noticeRows[0].line).toContain("[sidecar] connected");

    // The notice is wider than the row it has to fit on, so it is clipped rather
    // than wrapped: its tail is only in the transcript.
    expect(noticeRows[0].line).not.toContain("runner_upstream_error");
    expect(after.some((line) => line.includes("runner_upstream_error"))).toBe(true);

    // The header is still exactly three rows, so nothing below it moved.
    expect(noticeRows[0].y).toBe(1);
    expect(after.findIndex((line) => line.includes("Sessions:"))).toBe(beforeSessions);
    expect(after.findIndex((line) => line.includes("[Install]"))).toBe(beforeActionBar);
    expect(after.findIndex((line) => line.includes("Ready. Input your prompt"))).toBe(
      beforeComposer,
    );
  } finally {
    terminal.keyCtrlC();
  }
});
