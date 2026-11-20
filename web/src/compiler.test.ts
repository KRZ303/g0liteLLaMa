import { expect, test } from 'bun:test';
import { mkdtemp, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { build, type Plugin } from 'vite';
import { createCompilerGate } from '../vite.config';

async function buildProbe(source: string, plugins: Plugin[] = []) {
  const root = await mkdtemp(join(tmpdir(), 'g0litellama-compiler-'));
  try {
    await Promise.all([
      writeFile(join(root, 'index.html'), '<script type="module" src="/entry.tsx"></script>'),
      writeFile(join(root, 'entry.tsx'), "import { Probe } from './probe'; window.addEventListener('load', Probe);"),
      writeFile(join(root, 'probe.tsx'), source),
    ]);
    return await build({
      configFile: fileURLToPath(new URL('../vite.config.ts', import.meta.url)),
      root,
      plugins,
      logLevel: 'silent',
      build: {
        write: false,
        rolldownOptions: { external: [/^react(?:\/|$)/] },
      },
    });
  } finally {
    await rm(root, { recursive: true, force: true });
  }
}

test.each(['use no memo', 'use no forget'])('rejects the file-level "%s" directive', async (directive) => {
  const diagnostic = new RegExp(
    `probe\\.tsx: React Compiler opt-out at file scope: "${directive}"[\\s\\S]*> 2 \\| "${directive}";`,
  );
  await expect(buildProbe(`// Probe\n"${directive}";\nexport function Probe() { return <span />; }`))
    .rejects.toThrow(diagnostic);
});

test('allows compiler opt-out text outside the file directive prologue', async () => {
  await expect(buildProbe(`
    // "use no forget";
    export function Probe() {
      return <span>use no memo</span>;
    }
  `)).resolves.toBeDefined();
});

test.each(['use no memo', 'use no forget'])('rejects the function-level "%s" opt-out', async (directive) => {
  await expect(buildProbe(`export function Probe() { "${directive}"; return <span />; }`))
    .rejects.toThrow(/React Compiler skipped .*probe\.tsx:1:/);
});

test.each(['use no memo', 'use no forget'])('rejects a compiler error with the "%s" opt-out', async (directive) => {
  await expect(buildProbe(`import { useState } from 'react';
export function Probe({ enabled }) {
  "${directive}";
  if (enabled) useState(0);
  return <span />;
}`)).rejects.toThrow(/React Compiler error .*probe\.tsx:2: Hooks must always be called in a consistent order/);
});

test('fails the build when the compiler reports a PipelineError', async () => {
  const { logger, plugin } = createCompilerGate();
  await expect(buildProbe('export function Probe() { return <span />; }', [plugin, {
    name: 'emit-compiler-pipeline-error',
    buildStart() { logger.logEvent('probe.tsx', { kind: 'PipelineError', fnLoc: null, data: 'Fixture pipeline failure' }); },
  }])).rejects.toThrow(/React Compiler error .*probe\.tsx: Fixture pipeline failure/);
});
