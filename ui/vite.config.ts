import { relative, sep } from 'node:path';
import { fileURLToPath } from 'node:url';
import type { PluginObject } from '@babel/core';
import babel from '@rolldown/plugin-babel';
import tailwindcss from '@tailwindcss/vite';
import react, { reactCompilerPreset } from '@vitejs/plugin-react';
import type { Logger } from 'babel-plugin-react-compiler';
import { defineConfig, type Plugin } from 'vite';
import { assertProductionSessionBoundary } from '../scripts/vite-session-boundary.ts';

function rejectFileCompilerOptOut(): PluginObject {
  return {
    name: 'reject-file-react-compiler-opt-out',
    pre(file) {
      const directive = file.ast.program.directives.find(({ value }) =>
        value.value === 'use no memo' || value.value === 'use no forget');
      if (directive) {
        throw file.buildCodeFrameError(directive,
          `React Compiler opt-out at file scope: "${directive.value.value}". Move it into the function.`);
      }
    },
  };
}

const compilerExceptions = new Set<string>(); // Source paths and lines relative to this config, with reasons.
const configDirectory = fileURLToPath(new URL('.', import.meta.url));

export function createCompilerGate() {
  const failures = new Set<string>();
  const plugin: Plugin = {
    name: 'check-react-compiler',
    apply: 'build',
    buildEnd(error) {
      if (!error && failures.size) this.error([...failures].sort().join('\n'));
    },
  };
  const logger: Logger = {
    logEvent(filename, event) {
      if (event.kind !== 'CompileError' && event.kind !== 'CompileSkip' && event.kind !== 'PipelineError') return;
      const location = event.fnLoc ?? (event.kind === 'CompileError' ? event.detail.primaryLocation() :
        event.kind === 'CompileSkip' ? event.loc : undefined);
      const line = location && typeof location !== 'symbol' ? `:${location.start.line}` : '';
      const path = filename ? relative(configDirectory, filename).split(sep).join('/') : '(unknown source)';
      const source = path + line;
      if (compilerExceptions.has(source)) return;
      const reason = event.kind === 'CompileError' ? event.detail.reason : event.kind === 'CompileSkip' ? event.reason : event.data;
      failures.add(`React Compiler ${event.kind === 'CompileSkip' ? 'skipped' : 'error'} ${source}: ${reason}`);
    },
  };
  return { plugin, logger };
}

export default defineConfig(({ command }) => {
  const gate = createCompilerGate();
  return {
    root: 'ui',
    plugins: [
      tailwindcss(),
      react(),
      babel({
        plugins: command === 'build' ? [rejectFileCompilerOptOut] : [],
        presets: [reactCompilerPreset({
          panicThreshold: 'none',
          logger: command === 'build' ? gate.logger : undefined,
        })],
      }),
      gate.plugin,
      assertProductionSessionBoundary(),
    ],
    resolve: {
      alias: {
        '@': fileURLToPath(new URL('./src', import.meta.url)),
        '@shared': fileURLToPath(new URL('../web/src', import.meta.url)),
      },
    },
    build: {
      outDir: '../web/dist',
      emptyOutDir: true,
      assetsInlineLimit: 0,
      target: 'es2022',
    },
    server: {
      host: '127.0.0.1',
      port: 5173,
      strictPort: true,
    },
  };
});
