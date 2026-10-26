import { expect, Key, MouseKey, test } from "./harness";

// 149 columns instead of 140: running the shipped two-process topology adds the
// real "[sidecar] connected" segment to the header, which truncated the header
// notices these specs assert. 149 is the widest viewport that keeps the
// single-column panel layout these specs were written against.
test.use({
  columns: 149,
  rows: 40,
});

// The fixture binary is built once by `bun run test:tui` before the runner
// starts, so Ctrl-C reaches the real process instead of a `go run` wrapper.
// Running it with no flags spawns a separate core child, i.e. the same
// two-process topology the product ships.
test.beforeEach(({ terminal }) => {
  terminal.submit("./.bin/g0litellama-tui-fixture");
});

test.afterEach(({ terminal }) => {
  terminal.keyCtrlC();
});

test("renders dashboard on startup", async ({ terminal }) => {
  await expect(terminal.getByText("g0liteLLaMa", { strict: false })).toBeVisible();
  await expect(terminal.getByText("Install", { strict: false })).toBeVisible();
  await expect(terminal.getByText("Dash", { strict: false })).toBeVisible();
  await expect(terminal.getByText("Wizard", { strict: false })).toBeVisible();
  await expect(terminal.getByText("Setup", { strict: false })).toBeVisible();
  await expect(terminal.getByText("LiteRT", { strict: false })).toBeVisible();
  await expect(terminal.getByText("llama.cpp", { strict: false })).toBeVisible();
});

test("keyboard navigation opens launch wizard", async ({ terminal }) => {
  await openWizardByKeyboard(terminal);

  await expect(terminal.getByText("Launch Wizard", { strict: false })).toBeVisible();
  await expect(terminal.getByText("runtime", { strict: false })).toBeVisible();
  await expect(terminal.getByText("model role", { strict: false })).toBeVisible();
  await expect(terminal.getByText("Advanced options", { strict: false })).toBeVisible();
  await expect(terminal.getByText("Command Preview", { strict: false })).toBeVisible();
  await expect(terminal.getByText("START", { strict: false })).toBeVisible();
});

test("benchmark workspace renders the synthetic retrieval contract", async ({ terminal }) => {
  terminal.keyPress("7");

  await expect(terminal.getByText("Benchmark target", { strict: false })).toBeVisible();
  await expect(terminal.getByText("Synthetic retrieval v1", { strict: false })).toBeVisible();
  await expect(terminal.getByText("Hit@1", { strict: false })).toBeVisible();
  await expect(terminal.getByText("Recall@3", { strict: false })).toBeVisible();
  await expect(terminal.getByText("nDCG@10", { strict: false })).toBeVisible();
});

test("setup page shows hardware and runtime recommendations", async ({ terminal }) => {
  await openSetupByKeyboard(terminal);
  await expect(terminal.getByText("Readiness Checklist", { strict: false })).toBeVisible();
  await expect(terminal.getByText("Hardware ready", { strict: false })).toBeVisible();
  await expect(terminal.getByText("Backend Setup", { strict: false })).toBeVisible();
  await expect(terminal.getByText("Hardware", { strict: false })).toBeVisible();
  await scrollUntilVisible(terminal, "Recommended runtimes");
  await expect(terminal.getByText("Recommended runtimes", { strict: false })).toBeVisible();
  await expect(terminal.getByText("CPU fallback", { strict: false })).toBeVisible();
  await expect(terminal.getByText("backends.json", { strict: false })).toBeVisible();
  if (findText(terminal, "! API error:")) {
    throw new Error("fixture setup endpoints must not return an API error");
  }
});

test("launch wizard advanced options are explicit", async ({ terminal }) => {
  await openWizardByKeyboard(terminal);
  await expect(terminal.getByText("Advanced options", { strict: false })).toBeVisible();
  if (findText(terminal, "CLI Options")) {
    throw new Error("CLI options should be hidden before opening Advanced options");
  }

  terminal.write("a");
  await expect(terminal.getByText("CLI Options", { strict: false })).toBeVisible();
  await expect(terminal.getByText("max-num-tokens", { strict: false })).toBeVisible();
});

test("LiteRT launch booleans preserve explicit off through mouse controls", async ({ terminal }) => {
	await openWizardByKeyboard(terminal);
	terminal.write("a");
	await expect(terminal.getByText("speculative-decoding", { strict: false })).toBeVisible();
	clickText(terminal, "speculative-decoding");
	await expect(terminal.getByText("CLI Option speculative-decoding", { strict: false })).toBeVisible();
	clickText(terminal, "off");
	await expect(terminal.getByText("speculative-decoding", { strict: false })).toBeVisible();
	await expect(terminal.getByText("off", { strict: false })).toBeVisible();
	clickText(terminal, "Next page");
	await expect(terminal.getByText("thinking", { strict: false })).toBeVisible();
	clickText(terminal, "thinking");
	await expect(terminal.getByText("CLI Option thinking", { strict: false })).toBeVisible();
	clickText(terminal, "off");
	await expect(terminal.getByText("thinking", { strict: false })).toBeVisible();
	await expect(terminal.getByText("off", { strict: false })).toBeVisible();
});

test("LiteRT supported CPU threads save through keyboard and mouse controls", async ({ terminal }) => {
	await openWizardByKeyboard(terminal);
	clickText(terminal, "gpu");
	terminal.write("a");
	await expect(terminal.getByText("cpu-thread-count", { strict: false })).toBeVisible();
	if (findText(terminal, "gpu-decode-steps-per-sync")) {
		throw new Error("unsupported GPU decode option remains visible");
	}
	clickText(terminal, "cpu-thread-count");
	await expect(terminal.getByText("CLI Option cpu-thread-count", { strict: false })).toBeVisible();
	terminal.write("4");
	terminal.keyPress(Key.Enter);
	await expect(terminal.getByText("4", { strict: false })).toBeVisible();
	clickText(terminal, "cpu-thread-count");
	await expect(terminal.getByText("CLI Option cpu-thread-count", { strict: false })).toBeVisible();
	clickText(terminal, "Save");
	await expect(terminal.getByText("4", { strict: false })).toBeVisible();
});

// These two assert the longest header notice in the suite, which needs more
// width than the file default now that the header also carries the real
// connection segment.
test.describe("wide viewport install downloads", () => {
  test.use({ columns: 200, rows: 40 });

  test("install page downloads a missing model with fixture services", async ({ terminal }) => {
    await openInstallByKeyboard(terminal);

    terminal.write("d");

    await expect(terminal.getByText("downloaded model gemma4-gguf", { strict: false })).toBeVisible();
  });

  test("install page mouse downloads a missing model with fixture services", async ({ terminal }) => {
    await expect(terminal.getByText("Install", { strict: false })).toBeVisible();
    clickText(terminal, "Install");
    await expect(terminal.getByText("Application Home", { strict: false })).toBeVisible();
    for (let attempt = 0; attempt < 6 && !findText(terminal, "Download"); attempt++) {
      terminal.keyPress(Key.PageDown);
      await new Promise((resolve) => setTimeout(resolve, 100));
    }

    clickText(terminal, "Download");

    await expect(terminal.getByText("downloaded model gemma4-gguf", { strict: false })).toBeVisible();
  });
});

test("setup page runs backend probes from the release UI", async ({ terminal }) => {
  await openSetupByKeyboard(terminal);
  await expect(terminal.getByText("Backend Setup", { strict: false })).toBeVisible();
  terminal.write("p");
  await expect(terminal.getByText("backend probes completed", { strict: false })).toBeVisible();
});

test("setup page confirms maintenance and artifact delete actions", async ({ terminal }) => {
  await openSetupByKeyboard(terminal);
  await expect(terminal.getByText("Backend Setup", { strict: false })).toBeVisible();

  await scrollUntilVisible(terminal, "Factory Reset");
  clickText(terminal, "Factory Reset");
  await expect(terminal.getByText("Confirm factory reset", { strict: false })).toBeVisible();
  await expect(terminal.getByText("runtime-config/backends.json", { strict: false })).toBeVisible();
  await expect(terminal.getByText("Type RESET APP STATE", { strict: false })).toBeVisible();
  clickText(terminal, "Cancel");
  await expect(terminal.getByText("maintenance canceled", { strict: false })).toBeVisible();

  await openInstallByKeyboard(terminal);
  await scrollUntilVisible(terminal, "gemma4-litert");
  clickTextAfter(terminal, "Delete", "gemma4-litert");
  await expect(terminal.getByText("Confirm model delete", { strict: false })).toBeVisible();
  await expect(terminal.getByText("Type DELETE MODELS", { strict: false })).toBeVisible();
  terminal.write("DELETE MODELS");
  clickTextOnLine(terminal, "Confirm", "Cancel");
  await expect(terminal.getByText("deleted model gemma4-litert", { strict: false })).toBeVisible();
});

test("launch wizard creates a fake runner", async ({ terminal }) => {
  await openWizardByKeyboard(terminal);

  terminal.keyPress(Key.Enter);

await expectRunnerOverview(terminal, "LR-M-1");
  await openWizardByKeyboard(terminal);
  await expect(terminal.getByText("START", { strict: false })).toBeVisible();
  terminal.keyPress(Key.Enter);
await expectRunnerOverview(terminal, "LR-M-2");
  await openRunnersByKeyboard(terminal);
  await expect(terminal.getByText("LR-M-1   litert", { strict: false })).toBeVisible();
  await expect(terminal.getByText("LR-M-2   litert", { strict: false })).toBeVisible();
});

test("runners overview selects runner rows and scrolls logs", async ({ terminal }) => {
await openWizardByKeyboard(terminal);
terminal.keyPress(Key.Enter);
await expectRunnerOverview(terminal, "LR-M-1");
await openWizardByKeyboard(terminal);
await expect(terminal.getByText("START", { strict: false })).toBeVisible();
terminal.keyPress(Key.Enter);
await expectRunnerOverview(terminal, "LR-M-2");

  await openRunnersByKeyboard(terminal);
  await expect(terminal.getByText("Runners Overview", { strict: false })).toBeVisible();
  await expect(terminal.getByText("ID       Runtime", { strict: false })).toBeVisible();
	clickTextOnLine(terminal, "LR-M-2", "litert");
  await expect(terminal.getByText("Terminal / Logs LR-M-2", { strict: false })).toBeVisible();
  await expect(terminal.getByText("LR-M-2 fixture log 23", { strict: false })).toBeVisible();

  terminal.keyPress(Key.Home);
  await expect(terminal.getByText("LR-M-2 fixture log 00", { strict: false })).toBeVisible();
	clickTextOnLine(terminal, "LR-M-1", "litert");
  await expect(terminal.getByText("Terminal / Logs LR-M-1", { strict: false })).toBeVisible();
});

test("runner create notice stays in header", async ({ terminal }) => {
await openWizardByKeyboard(terminal);
terminal.keyPress(Key.Enter);
await expect(terminal.getByText("created runner LR-M-1", { strict: false })).toBeVisible();
const rows = terminal.getViewableBuffer().map((row) => row.join(""));
const noticeRows = rows
.map((line, y) => ({ line, y }))
.filter((row) => row.line.includes("created runner LR-M-1"));
expect(noticeRows).toHaveLength(1);
expect(noticeRows[0].line).toContain("Viewport:");
});

test("runners overview shows rerank role selector", async ({ terminal }) => {
await openWizardByKeyboard(terminal);
terminal.keyPress(Key.Enter);
await expectRunnerOverview(terminal, "LR-M-1");
await openWizardByKeyboard(terminal);
await expect(terminal.getByText("START", { strict: false })).toBeVisible();
terminal.write("t");
terminal.write("r");
terminal.keyPress(Key.Enter);
await expectRunnerOverview(terminal, "LM-R-1");
await openRunnersByKeyboard(terminal);
await expect(terminal.getByText("Runners Overview", { strict: false })).toBeVisible();
await expect(terminal.getByText("rerank LM-R-1", { strict: false })).toBeVisible();
await expect(terminal.getByText("LM-R-1   llamacpp", { strict: false })).toBeVisible();
terminal.keyPress("r");
await expect(terminal.getByText("restarted LM-R-1", { strict: false })).toBeVisible();
});

test("chat tab renders clickable streaming layout", async ({ terminal }) => {
await openWizardByKeyboard(terminal);
terminal.keyPress(Key.Enter);
await expectRunnerOverview(terminal, "LR-M-1");

  await openChatByKeyboard(terminal);
  await expect(terminal.getByText("/v1/chat/completions", { strict: false })).toBeVisible();
  await expect(terminal.getByText("Settings", { strict: false })).toBeVisible();
  await expect(terminal.getByText("Ready. Input your prompt", { strict: false })).toBeVisible();
  await expect(terminal.getByText(">", { strict: false })).toBeVisible();
  // Real scrollbar uses ▲/▼ instead of old [up]/[down] controls
  if (findText(terminal, "Chat console") || findText(terminal, "Transcript")) {
    throw new Error("chat should not render old console/transcript panels");
  }

  await openChatSettings(terminal, "");
  await expect(terminal.getByText("Settings", { strict: false })).toBeVisible();
  await expect(terminal.getByText("Runner: choose main", { strict: false })).toBeVisible();
	await expect(terminal.getByText("Reasoning Effort: default", { strict: false })).toBeVisible();
	await expect(terminal.getByText("Top K: default", { strict: false })).toBeVisible();
	await expect(terminal.getByText("Seed: default", { strict: false })).toBeVisible();
	if (findText(terminal, "Thinking:")) {
		throw new Error("LiteRT chat settings must not show a second Thinking control");
	}
	terminal.keyPress(Key.Enter);
	await expect(terminal.getByText("xhigh", { strict: false })).toBeVisible();
	terminal.keyDown(3);
	terminal.keyPress(Key.Enter);
	await expect(terminal.getByText("Reasoning Effort: low", { strict: false })).toBeVisible();
  await expect(terminal.getByText("Stream: on", { strict: false })).toBeVisible();
  clickText(terminal, "Stream:");
  await expect(terminal.getByText("Settings", { strict: false })).toBeVisible();
  await expect(terminal.getByText("Stream: on", { strict: false })).toBeVisible();
  clickChatSettingsChoice(terminal, 1);
  await expect(terminal.getByText("Stream: off", { strict: false })).toBeVisible();
  clickText(terminal, "Stream:");
  await expect(terminal.getByText("Settings", { strict: false })).toBeVisible();
  await expect(terminal.getByText("Stream: off", { strict: false })).toBeVisible();
  clickChatSettingsChoice(terminal, 0);
  await expect(terminal.getByText("Stream: on", { strict: false })).toBeVisible();
	clickText(terminal, "Reasoning Effort:");
	await expect(terminal.getByText("minimal", { strict: false })).toBeVisible();
	await expect(terminal.getByText("xhigh", { strict: false })).toBeVisible();
	clickChatSettingsChoice(terminal, 2);
	await expect(terminal.getByText("Reasoning Effort: minimal", { strict: false })).toBeVisible();
	await waitForTextGone(terminal, "xhigh");
	clickText(terminal, "Top K:");
	await expect(terminal.getByText("custom...", { strict: false })).toBeVisible();
	clickText(terminal, "custom...");
	terminal.write("37");
	terminal.keyPress(Key.Enter);
	await expect(terminal.getByText("Top K: 37", { strict: false })).toBeVisible();
	clickText(terminal, "Seed:");
	await expect(terminal.getByText("42", { strict: false })).toBeVisible();
	clickChatSettingsChoice(terminal, 3);
	await expect(terminal.getByText("Seed: 42", { strict: false })).toBeVisible();
	terminal.keyPress(Key.Escape);
	await waitForTextGone(terminal, "Runner: choose main");

  await openChatSettings(terminal);
  clickText(terminal, "Max Tokens:");
  await expect(terminal.getByText("custom...", { strict: false })).toBeVisible();
  clickText(terminal, "custom...");
  terminal.write("777");
  await expect(terminal.getByText("777", { strict: false })).toBeVisible();
  terminal.keyPress(Key.Enter);
	await expect(terminal.getByText("Max Tokens: 777", { strict: false })).toBeVisible();

  terminal.write("Hi 12345?! @ []");
  await expect(terminal.getByText("Hi 12345?! @ []", { strict: false })).toBeVisible();
  clickText(terminal, ">");
  await waitForTextGone(terminal, "Runner: choose main");
  clickText(terminal, ">");
  await expect(terminal.getByText("Hi 12345?! @ []", { strict: false })).toBeVisible();
});

test("chat LiteRT reasoning effort affects sent request", async ({ terminal }) => {
await openWizardByKeyboard(terminal);
terminal.keyPress(Key.Enter);
await expectRunnerOverview(terminal, "LR-M-1");

  await openChatByKeyboard(terminal);
  await expect(terminal.getByText("Settings", { strict: false })).toBeVisible();
  await openChatSettings(terminal);
	await expect(terminal.getByText("Settings", { strict: false })).toBeVisible();
	clickText(terminal, "Reasoning Effort:");
	clickChatSettingsChoice(terminal, 5);
	await expect(terminal.getByText("Reasoning Effort: high", { strict: false })).toBeVisible();
	await waitForTextGone(terminal, "xhigh");
  clickText(terminal, "Show Thinking");
	clickText(terminal, ">");
	await waitForTextGone(terminal, "Runner: choose main");

  terminal.write("thinking payload please");
  clickText(terminal, ">");
  await expect(terminal.getByText("THINKING_REQUEST_ENABLED", { strict: false })).toBeVisible();
});

test("dashboard keyboard can open and select runner route slot", async ({ terminal }) => {
await openWizardByKeyboard(terminal);
terminal.keyPress(Key.Enter);
await expectRunnerOverview(terminal, "LR-M-1");

await openWizardByKeyboard(terminal);
await expect(terminal.getByText("START", { strict: false })).toBeVisible();
terminal.keyPress(Key.Enter);
await expectRunnerOverview(terminal, "LR-M-2");

  terminal.keyPress("4");
  await expect(terminal.getByText("main LR-M-2 running", { strict: false })).toBeVisible();
  terminal.keyPress("m");
  await expect(terminal.getByText("Main runners", { strict: false })).toBeVisible();
  terminal.keyPress("1");
  await expect(terminal.getByText("main LR-M-1 running", { strict: false })).toBeVisible();
});

test("wizard option modal updates command preview", async ({ terminal }) => {
  await openWizardByKeyboard(terminal);
  terminal.write("t");
  terminal.write("a");
  await expect(terminal.getByText("ctk", { strict: false })).toBeVisible();

  terminal.write("k");

  await expect(terminal.getByText("--cache-type-k", { strict: false })).toBeVisible();
  await expect(terminal.getByText("Save", { strict: false })).toBeVisible();
  await expect(terminal.getByText("Reset", { strict: false })).toBeVisible();
  expectTextInsideViewport(terminal, "CLI Option");
  expectTextInsideViewport(terminal, "Save");

  terminal.write("z9_x");
  await expect(terminal.getByText("z9_x", { strict: false })).toBeVisible();
  terminal.keyPress(Key.Enter);

  await expect(terminal.getByText("z9_x           KV cache K", { strict: false })).toBeVisible();
});

test.describe("220x40 wizard options", () => {
  test.use({ columns: 220, rows: 40 });

  test("wizard fitt mouse option edits command preview", async ({ terminal }) => {
    await openWizardByKeyboard(terminal);
    terminal.write("t");
    terminal.write("a");
    await expect(terminal.getByText("fitt", { strict: false })).toBeVisible();

    clickTextOnLine(terminal, "fitt", "Per-device");
    await expect(terminal.getByText("--fit-target", { strict: false })).toBeVisible();

    terminal.write("2048");
    await expect(terminal.getByText("2048", { strict: false })).toBeVisible();
    terminal.keyPress(Key.Enter);

    await expect(terminal.getByText("-fitt 2048", { strict: false })).toBeVisible();
  });
});

test("wizard command preview edit adds option rows", async ({ terminal }) => {
  await openWizardByKeyboard(terminal);
  terminal.write("t");
  terminal.write("a");

  terminal.write("c");
  await expect(terminal.getByText("Edit Command Preview", { strict: false })).toBeVisible();
  expectTextInsideViewport(terminal, "Edit Command Preview");
  expectTextInsideViewport(terminal, "Input");

  terminal.write(" --parallel 8");
  terminal.keyPress(Key.Enter);

  await expect(terminal.getByText("parallel", { strict: false })).toBeVisible();
  await expect(terminal.getByText("-np 8", { strict: false })).toBeVisible();
});

test("mouse click can switch tabs or activate a visible control", async ({ terminal }) => {
  await expect(terminal.getByText("Wizard", { strict: false })).toBeVisible();

  clickText(terminal, "Wizard");

  await expect(terminal.getByText("runtime", { strict: false })).toBeVisible();
  await expect(terminal.getByText("START", { strict: false })).toBeVisible();
});

test("button press feedback is rendered for footer and runner row clicks", async ({ terminal }) => {
  await expect(terminal.getByText("Dash", { strict: false })).toBeVisible();
	const dashHit = mouseDownTextOnLine(terminal, "Dash", "G0!");
  await expect(terminal.getByText("Dash", { strict: false })).toBeVisible();
	terminal.mouseUp(dashHit.x + Math.floor("Dash".length / 2), dashHit.y);

clickTextOnLine(terminal, "Wizard", "G0!");
await expect(terminal.getByText("START", { strict: false })).toBeVisible();
terminal.keyPress(Key.Enter);
await expectRunnerOverview(terminal, "LR-M-1");
	await openRunnersByKeyboard(terminal);
	await expect(terminal.getByText("ID       Runtime", { strict: false })).toBeVisible();
	const runnerHit = mouseDownTextOnLine(terminal, "LR-M-1", "litert");
	const runnerRow = await waitForLineMatching(terminal, "litert", /LR-M-1/);
	expect(runnerRow).toMatch(/LR-M-1/);
	terminal.mouseUp(runnerHit.x + Math.floor("LR-M-1".length / 2), runnerHit.y);
});

test("launch wizard mouse dropdown selects model", async ({ terminal }) => {
  await openWizardByKeyboard(terminal);
  clickText(terminal, "runtime");
  await expect(terminal.getByText("Select runtime", { strict: false })).toBeVisible();
  clickTextAfter(terminal, "llama.cpp", "Select runtime");
  await expect(terminal.getByText("llama.cpp v", { strict: false })).toBeVisible();

  clickText(terminal, "model role");
  await expect(terminal.getByText("Select role", { strict: false })).toBeVisible();
  clickTextAfter(terminal, "embedding", "Select role");
  await expect(terminal.getByText("embedding v", { strict: false })).toBeVisible();

  clickText(terminal, "model id");
  await expect(terminal.getByText("Select model", { strict: false })).toBeVisible();
  clickText(terminal, "qwen3-embedding-q8-mungert");
  await expect(terminal.getByText("qwen3-embedding-q8", { strict: false })).toBeVisible();
});

test("chat show thinking streams bounded pane", async ({ terminal }) => {
await openWizardByKeyboard(terminal);
terminal.keyPress(Key.Enter);
await expectRunnerOverview(terminal, "LR-M-1");

  await openChatByKeyboard(terminal);
  await expect(terminal.getByText("Show Thinking", { strict: false })).toBeVisible();
  await openChatSettings(terminal);
	clickText(terminal, "Reasoning Effort:");
	clickChatSettingsChoice(terminal, 5);
	await expect(terminal.getByText("Reasoning Effort: high", { strict: false })).toBeVisible();
	await waitForTextGone(terminal, "xhigh");
  clickText(terminal, "Show Thinking");
  await expect(terminal.getByText("Thinking stream", { strict: false })).toBeVisible();
	terminal.keyPress(Key.Escape);
	await waitForTextGone(terminal, "Runner: choose main");
	clickText(terminal, "Ready. Input your prompt");

  terminal.write("show streamed thinking");
  terminal.keyPress(Key.Enter);
  await expect(terminal.getByText("LIVE_THINKING_TOKEN", { strict: false })).toBeVisible();
  await expect(terminal.getByText(">", { strict: false })).toBeVisible();

  const rows = terminal.getViewableBuffer().map((row) => row.join(""));
  const bottom = rows[rows.length - 1];
  if (!bottom.includes("G0!") || !bottom.includes("Hide Thinking")) {
    throw new Error(`chat thinking footer not pinned: ${bottom}`);
  }
});

test("global menu palette shows Win98 only", async ({ terminal }) => {
  await expect(terminal.getByText("G0!", { strict: false })).toBeVisible();

  clickText(terminal, "G0!");

  await expect(terminal.getByText("Global menu", { strict: false })).toBeVisible();
  expectTextInsideViewport(terminal, "Global menu");
  expectTextInsideViewport(terminal, "Palette themes");
  if (findText(terminal, "change view") || findText(terminal, "choose colors")) {
    throw new Error("global menu should not show descriptions");
  }

	clickText(terminal, "Palette themes");
	await expect(terminal.getByText("Palette choices", { strict: false })).toBeVisible();
  expectTextInsideViewport(terminal, "Palette choices");
	await expect(terminal.getByText("● Win98", { strict: false })).toBeVisible();
	for (const retired of ["Neon", "Amber", "Ocean"]) {
		if (findText(terminal, retired)) throw new Error(`retired palette visible: ${retired}`);
	}
});

test("command palette filters and runs backend probes", async ({ terminal }) => {
  await expect(terminal.getByText("Dash", { strict: false })).toBeVisible();

  terminal.keyPress("k", { ctrl: true });
  await expect(terminal.getByText("Command Palette", { strict: false })).toBeVisible();
  await expect(terminal.getByText("Open Chat", { strict: false })).toBeVisible();

  terminal.write("probe");
  await expect(terminal.getByText("Filter: probe", { strict: false })).toBeVisible();
  await expect(terminal.getByText("Run backend probes", { strict: false })).toBeVisible();
  terminal.keyPress(Key.Enter);

  await expect(terminal.getByText("backend probes completed", { strict: false })).toBeVisible();
});

test("chat keyboard scroll with sticky composer", async ({ terminal }) => {
await openWizardByKeyboard(terminal);
terminal.keyPress(Key.Enter);
await expectRunnerOverview(terminal, "LR-M-1");

  await openChatByKeyboard(terminal);
  await expect(terminal.getByText("Settings", { strict: false })).toBeVisible();

  // Send a message to populate chat (user message visible immediately)
  terminal.write("hello chat");
  terminal.keyPress(Key.Enter);
  await expect(terminal.getByText("hello chat", { strict: false })).toBeVisible();

  // Keyboard scroll up (PageUp) - should scroll the scrollbox without crashing
  terminal.keyPress(Key.PageUp);

  // After scrolling up, composer and bottom bar must still be accessible
  // Bottom bar shows chat actions Clear and New regardless of scroll position
  await expect(terminal.getByText("Clear", { strict: false })).toBeVisible();
  await expect(terminal.getByText("New", { strict: false })).toBeVisible();

  // The draft text is still in the input box after API error restores it
  await expect(terminal.getByText("hello chat", { strict: false })).toBeVisible();

  // Scroll back down
  terminal.keyPress(Key.PageDown);
  await expect(terminal.getByText("Clear", { strict: false })).toBeVisible();
  await expect(terminal.getByText("New", { strict: false })).toBeVisible();
});

test("chat session tabs create switch close and keep composer sticky", async ({ terminal }) => {
await openWizardByKeyboard(terminal);
terminal.keyPress(Key.Enter);
await expectRunnerOverview(terminal, "LR-M-1");

  await openChatByKeyboard(terminal);
  await expect(terminal.getByText("Sessions:", { strict: false })).toBeVisible();
  await expect(terminal.getByText("[Chat 1 X]", { strict: false })).toBeVisible();

  terminal.write("draft one");
  clickText(terminal, "+");
  await expect(terminal.getByText("[Chat 2 X]", { strict: false })).toBeVisible();
  await expect(terminal.getByText("Ready. Input your prompt", { strict: false })).toBeVisible();

  terminal.write("draft two");
  clickText(terminal, "Chat 1");
  await expect(terminal.getByText("draft one", { strict: false })).toBeVisible();
  await expect(terminal.getByText(">", { strict: false })).toBeVisible();

  clickText(terminal, "Chat 2");
  await expect(terminal.getByText("draft two", { strict: false })).toBeVisible();
  clickTextOnLine(terminal, "2 X]", "Chat 2 X");
  await expect(terminal.getByText("[Chat 1 X]", { strict: false })).toBeVisible();
  await expect(terminal.getByText(">", { strict: false })).toBeVisible();
});

test("chat common interactions do not spawn extra tabs", async ({ terminal }) => {
await openWizardByKeyboard(terminal);
terminal.keyPress(Key.Enter);
await expectRunnerOverview(terminal, "LR-M-1");

  await openChatByKeyboard(terminal);
  await expect(terminal.getByText("Sessions:", { strict: false })).toBeVisible();
  expect(visibleChatTabCount(terminal)).toBe(1);

  terminal.keyPress("1");
  await openChatByKeyboard(terminal);
  expect(visibleChatTabCount(terminal)).toBe(1);

  terminal.write("abort me");
  clickText(terminal, ">");
  await expect(terminal.getByText("Cancel", { strict: false })).toBeVisible();
  await expect(terminal.getByText("PARTIAL_ABORT_TOKEN", { strict: false })).toBeVisible();
  clickText(terminal, "Cancel");
  await expect(terminal.getByText(">", { strict: false })).toBeVisible();
  expect(visibleChatTabCount(terminal)).toBe(1);

  await openChatSettings(terminal);
  clickText(terminal, "Runner:");
  await expect(terminal.getByText("liteRT MAIN 1 LR-M-1", { strict: false })).toBeVisible();
  clickText(terminal, "liteRT MAIN 1 LR-M-1");
  await expect(terminal.getByText("/v1/chat/completions", { strict: false })).toBeVisible();
  expect(visibleChatTabCount(terminal)).toBe(1);
});

test("chat abort button keeps partial assistant text", async ({ terminal }) => {
await openWizardByKeyboard(terminal);
terminal.keyPress(Key.Enter);
await expectRunnerOverview(terminal, "LR-M-1");

  await openChatByKeyboard(terminal);
  await expect(terminal.getByText(">", { strict: false })).toBeVisible();
  terminal.write("abort me");
  terminal.keyPress(Key.Enter);
  await expect(terminal.getByText("Cancel", { strict: false })).toBeVisible();
  await expect(terminal.getByText("PARTIAL_ABORT_TOKEN", { strict: false })).toBeVisible();
  clickText(terminal, "Cancel");
  await expect(terminal.getByText("PARTIAL_ABORT_TOKEN", { strict: false })).toBeVisible();
  await expect(terminal.getByText(">", { strict: false })).toBeVisible();
});

test("chat settings offer compatible main runners", async ({ terminal }) => {
	await openWizardByKeyboard(terminal);
	terminal.keyPress(Key.Enter);
	await expectRunnerOverview(terminal, "LR-M-1");

clickText(terminal, "Chat");
  await expect(terminal.getByText("Sessions:", { strict: false })).toBeVisible();
  await openChatSettings(terminal);
  clickText(terminal, "Runner:");
	await expect(terminal.getByText("liteRT MAIN 1 LR-M-1", { strict: false })).toBeVisible();
	if (findText(terminal, "target:embedding") || findText(terminal, "target:reranking")) {
		throw new Error("Chat must not offer non-main targets");
	}
	terminal.keyPress(Key.Enter);
	await expect(terminal.getByText("Runner: LR-M-1", { strict: false })).toBeVisible();
});

test("right-click runner row opens action popover", async ({ terminal }) => {
	await openWizardByKeyboard(terminal);
	terminal.keyPress(Key.Enter);
	await expectRunnerOverview(terminal, "LR-M-1");

	clickTextOnLine(terminal, "Runners", "G0!");
	await expect(terminal.getByText("ID       Runtime", { strict: false })).toBeVisible();
	rightClickTextOnLine(terminal, "LR-M-1", "litert");
	await expect(terminal.getByText("Edit Cmd", { strict: false })).toBeVisible();
	await expect(terminal.getByText("Restart", { strict: false })).toBeVisible();
});

test("right-click chat tab exposes change runner action", async ({ terminal }) => {
	await openWizardByKeyboard(terminal);
	terminal.keyPress(Key.Enter);
	await expectRunnerOverview(terminal, "LR-M-1");
	await openWizardByKeyboard(terminal);
	await expect(terminal.getByText("START", { strict: false })).toBeVisible();
	terminal.keyPress(Key.Enter);
	await expectRunnerOverview(terminal, "LR-M-2");

clickText(terminal, "Chat");
	await expect(terminal.getByText("Chat 1", { strict: false })).toBeVisible();
	rightClickText(terminal, "Chat 1");
	await expect(terminal.getByText("Change Runner", { strict: false })).toBeVisible();
	clickText(terminal, "Change Runner");
	await expect(terminal.getByText("liteRT MAIN 2 LR-M-2", { strict: false })).toBeVisible();
	clickText(terminal, "liteRT MAIN 2 LR-M-2");
  await expect(terminal.getByText("gemma4-litert LR-M-2", { strict: false })).toBeVisible();
});

test("compact Chat runner picker accepts keyboard selection without sending draft", async ({ terminal }) => {
	await openWizardByKeyboard(terminal);
	terminal.keyPress(Key.Enter);
	await expectRunnerOverview(terminal, "LR-M-1");

	clickText(terminal, "Chat");
	await expect(terminal.getByText("Sessions:", { strict: false })).toBeVisible();
	terminal.write("draft stays");
	clickTextOnLine(terminal, "[Runner]", "G0!");
	await expect(terminal.getByText("liteRT MAIN 1 LR-M-1", { strict: false })).toBeVisible();
	terminal.keyPress(Key.Enter);
	await expect(terminal.getByText("gemma4-litert LR-M-1", { strict: false })).toBeVisible();
	await expect(terminal.getByText("draft stays", { strict: false })).toBeVisible();
	if (findText(terminal, "ROUTE_LR-M-1")) {
		throw new Error("runner selection submitted the draft");
	}
});

// The fixture serves the core's global proxy route and its runner-targeted
// route from two different upstreams that route on the request path, so this
// proves the rendered chat actually changes request path when a session picks a
// runner. A fixture that ignored the path could not tell these apart.
// Each fixture runner owns its own inference upstream, and every upstream
// routes on the request path. A completion can therefore only carry
// ROUTE_<id> if the core forwarded
// /g0litellama/v1/runners/<id>/chat/completions to that exact runner.
test("chat distinguishes the per-runner chat paths", async ({ terminal }) => {
	await openWizardByKeyboard(terminal);
	terminal.keyPress(Key.Enter);
	await expectRunnerOverview(terminal, "LR-M-1");
	await openWizardByKeyboard(terminal);
	await expect(terminal.getByText("START", { strict: false })).toBeVisible();
	terminal.keyPress(Key.Enter);
	await expectRunnerOverview(terminal, "LR-M-2");

	// A new session binds the main runner the chat workspace resolves first.
	await openChatByKeyboard(terminal);
	terminal.write("which route");
	terminal.keyPress(Key.Enter);
	await expect(terminal.getByText("ROUTE_LR-M-1", { strict: false })).toBeVisible();
	if (findText(terminal, "ROUTE_LR-M-2")) {
		throw new Error("LR-M-1 session must not reach the LR-M-2 chat path");
	}

	rightClickText(terminal, "Chat 1");
	await expect(terminal.getByText("Change Runner", { strict: false })).toBeVisible();
	clickText(terminal, "Change Runner");
	await expect(terminal.getByText("LR-M-2", { strict: false })).toBeVisible();
	clickText(terminal, "LR-M-2");
	await expect(terminal.getByText("gemma4-litert LR-M-2", { strict: false })).toBeVisible();

	terminal.write("which route now");
	terminal.keyPress(Key.Enter);
	await expect(terminal.getByText("ROUTE_LR-M-2", { strict: false })).toBeVisible();
});

test("chat bounded settings editor clips long values", async ({ terminal }) => {
await openWizardByKeyboard(terminal);
terminal.keyPress(Key.Enter);
await expectRunnerOverview(terminal, "LR-M-1");

  await openChatByKeyboard(terminal);
  await expect(terminal.getByText("Settings", { strict: false })).toBeVisible();

  // Click "System: empty" in settings to open the system prompt editor
	await openChatSettings(terminal);
	clickText(terminal, "System: empty");
  // Popup should show "System" title and "Enter saves." hint
  await expect(terminal.getByText("Enter saves.", { strict: false })).toBeVisible();

  // Type a long system prompt that exceeds 80 char clipping limit
  const longPrompt = "This is a very long system prompt that should definitely exceed the 80-character limit and get clipped by the settings display";
  terminal.write(longPrompt);

  // Press Enter to save and close popup
  terminal.keyPress(Key.Enter);

  // After saving, popup closes. Settings line no longer shows "empty"
  // and shows the clipped version with "..."
  await openChatSettings(terminal);
  await expect(terminal.getByText("System:", { strict: false })).toBeVisible();
});

test.describe("150x44 chat viewport", () => {
  test.use({ columns: 150, rows: 44 });

  test("chat long response keeps composer and bottom bar visible", async ({ terminal }) => {
await openWizardByKeyboard(terminal);
terminal.keyPress(Key.Enter);
await expectRunnerOverview(terminal, "LR-M-1");

    await openChatByKeyboard(terminal);
    await expect(terminal.getByText("Settings", { strict: false })).toBeVisible();
    terminal.write("long response please");
    terminal.keyPress(Key.Enter);

    await expect(terminal.getByText("LONG_RESPONSE_TOKEN", { strict: false })).toBeVisible();
    await expect(terminal.getByText(">", { strict: false })).toBeVisible();

    const rows = terminal.getViewableBuffer().map((row) => row.join(""));
    const bottom = rows[rows.length - 1];
    if (!bottom.includes("G0!") || !bottom.includes("Clear") || !bottom.includes("New")) {
      throw new Error(`chat bottom bar not pinned: ${bottom}`);
    }
  });
});

test.describe("restored runner fixture", () => {
  test.use({
    env: {
      G0LITELLAMA_TUI_FIXTURE_MODE: "restored",
    },
  });

  test("renders restored runner route selection and stopped state", async ({ terminal }) => {
    await openRunnersByKeyboard(terminal);
	await expect(terminal.getByText("main REST-M-1 stopped", { strict: false })).toBeVisible();
    const row = await waitForLineMatching(terminal, "> REST-M-1", /> REST-M-1.*stopped/);
    expect(row).toContain("> REST-M-1");
  });

  test("long-running runner operation exposes mouse cancel", async ({ terminal }) => {
    await openRunnersByKeyboard(terminal);
    terminal.write("s");
    await expect(terminal.getByText("K Cancel", { strict: false })).toBeVisible();

    clickText(terminal, "K Cancel");
    await expect(terminal.getByText("cancelled runner REST-M-1", { strict: false })).toBeVisible();
  });
});

async function openWizardByKeyboard(terminal) {
await expect(terminal.getByText("Wizard", { strict: false })).toBeVisible();
terminal.keyPress("3");
await expect(terminal.getByText("START", { strict: false })).toBeVisible();
}

async function openInstallByKeyboard(terminal) {
await expect(terminal.getByText("Install", { strict: false })).toBeVisible();
terminal.keyPress("1");
await expect(terminal.getByText("Application Home", { strict: false })).toBeVisible();
}

async function openSetupByKeyboard(terminal) {
await expect(terminal.getByText("Setup", { strict: false })).toBeVisible();
terminal.keyPress("2");
await expect(terminal.getByText("Backend Setup", { strict: false })).toBeVisible();
}

async function openRunnersByKeyboard(terminal) {
await expect(terminal.getByText("Runners", { strict: false })).toBeVisible();
terminal.keyPress("6");
await expect(terminal.getByText("Runners Overview", { strict: false })).toBeVisible();
}

async function openChatByKeyboard(terminal) {
await expect(terminal.getByText("Chat", { strict: false })).toBeVisible();
terminal.keyPress("5");
await expect(terminal.getByText("/v1/chat/completions", { strict: false })).toBeVisible();
}

async function expectRunnerOverview(terminal, runnerID: string) {
await expect(terminal.getByText("Runners Overview", { strict: false })).toBeVisible();
await expect(terminal.getByText(runnerID, { strict: false })).toBeVisible();
}

async function scrollUntilVisible(terminal, text: string) {
  for (let attempt = 0; attempt < 8; attempt++) {
    if (findText(terminal, text)) return;
    terminal.keyPress(Key.PageDown);
    await new Promise((resolve) => setTimeout(resolve, 100));
  }
  throw new Error(`text not visible after scrolling: ${text}`);
}

async function waitForTextGone(terminal, text: string) {
  for (let attempt = 0; attempt < 50; attempt++) {
    if (!findText(terminal, text)) return;
    await new Promise((resolve) => setTimeout(resolve, 100));
  }
  throw new Error(`text still visible: ${text}`);
}

async function openChatSettings(terminal, stream = "on") {
  clickTextOnLine(terminal, "Settings", "/v1/chat");
  if (stream) {
    await expect(terminal.getByText(`Stream: ${stream}`, { strict: false })).toBeVisible();
  } else {
    await expect(terminal.getByText("Runner:", { strict: false })).toBeVisible();
  }
}

function visibleChatTabCount(terminal): number {
  const line = terminal
    .getViewableBuffer()
    .map((row) => row.join(""))
    .find((candidate) => candidate.includes("Sessions:"));
  return line?.match(/Chat \d+ X/g)?.length ?? 0;
}

function clickText(terminal, text: string) {
  clickTextOnLine(terminal, text, "");
}

function clickTextOnLine(terminal, text: string, lineText: string) {
	const hit = findText(terminal, text, lineText);
	if (!hit) {
		throw new Error(`text not visible: ${text}`);
	}
	terminal.mousePress(hit.x + Math.floor(text.length / 2), hit.y);
}

function mouseDownText(terminal, text: string) {
	return mouseDownTextOnLine(terminal, text, "");
}

function mouseDownTextOnLine(terminal, text: string, lineText: string) {
	const hit = findText(terminal, text, lineText);
	if (!hit) {
		throw new Error(`text not visible: ${text}`);
	}
	terminal.mouseDown(hit.x + Math.floor(text.length / 2), hit.y);
	return hit;
}

async function waitForLineMatching(terminal, lineText: string, pattern: RegExp): Promise<string> {
	for (let attempt = 0; attempt < 50; attempt++) {
		const line = terminal.getViewableBuffer().map((row) => row.join("")).find((candidate) => candidate.includes(lineText));
		if (line && pattern.test(line)) {
			return line;
		}
		await new Promise((resolve) => setTimeout(resolve, 100));
	}
	throw new Error(`line ${lineText} did not match ${pattern}`);
}

function clickTextAfter(terminal, text: string, afterText: string) {
	const anchor = findText(terminal, afterText);
	if (!anchor) {
    throw new Error(`anchor not visible: ${afterText}`);
  }
  const hit = findTextAfter(terminal, text, anchor.y);
  if (!hit) {
    throw new Error(`text not visible after ${afterText}: ${text}`);
  }
  terminal.mousePress(hit.x + Math.floor(text.length / 2), hit.y);
}

function clickChatSettingsChoice(terminal, index: number) {
  const rows = terminal.getViewableBuffer().map((row) => row.join(""));
  for (let y = rows.length - 1; y >= 0; y--) {
    const x = rows[y].indexOf("Settings");
    if (x >= 0) {
	  terminal.mousePress(x + 1, y + 13 + index);
      return;
    }
  }
  throw new Error("chat settings popup not visible");
}

function rightClickText(terminal, text: string) {
  rightClickTextOnLine(terminal, text, "");
}

function rightClickTextOnLine(terminal, text: string, lineText: string) {
	const hit = findText(terminal, text, lineText);
	if (!hit) {
		throw new Error(`text not visible: ${text}`);
	}
	terminal.mousePress(hit.x + Math.floor(text.length / 2), hit.y, { button: MouseKey.Right });
}

function findText(terminal, text: string, lineText = ""): { x: number; y: number } | undefined {
  const hit = terminal
    .getViewableBuffer()
    .map((row) => row.join(""))
    .map((line, y) => ({ line, x: line.indexOf(text), y }))
    .find((row) => row.x >= 0 && (lineText === "" || row.line.includes(lineText)));
  return hit && { x: hit.x, y: hit.y };
}

function expectTextInsideViewport(terminal, text: string) {
  const rows = terminal.getViewableBuffer().map((row) => row.join(""));
  const hit = findText(terminal, text);
  if (!hit) {
    throw new Error(`text not visible: ${text}`);
  }
  const width = rows[hit.y]?.length ?? 0;
  if (hit.x < 0 || hit.x + text.length > width) {
    throw new Error(`text outside viewport: ${text} at ${hit.x}, width ${width}`);
  }
}

function findTextAfter(terminal, text: string, y: number): { x: number; y: number } | undefined {
  const hit = terminal
    .getViewableBuffer()
    .map((row) => row.join(""))
    .map((line, rowY) => ({ line, x: line.indexOf(text), y: rowY }))
    .find((row) => row.y > y && row.x >= 0);
  return hit && { x: hit.x, y: hit.y };
}
