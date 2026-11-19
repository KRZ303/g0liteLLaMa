import { fileURLToPath } from 'node:url';
import tailwindcss from '@tailwindcss/vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';
import { defineConfig, type Plugin } from 'vite';

// `$lib` mirrors the SvelteKit convention so shadcn-svelte components resolve
// the same way in Vite, svelte-check, and the TypeScript compiler.
const libDirectory = fileURLToPath(new URL('./src/lib', import.meta.url));

const productionDevOriginSentinel = 'http://production-must-not-use-dev-origin.invalid';

function assertProductionSessionBoundary(): Plugin {
  return {
    name: 'assert-production-session-boundary',
    generateBundle(_options, bundle) {
      for (const output of Object.values(bundle)) {
        if (
          output.type === 'chunk' &&
          (output.code.includes(productionDevOriginSentinel) ||
            output.code.includes('One-time development capability'))
        ) {
          this.error('production bundle retained the development session boundary');
        }
      }
    },
  };
}

export default defineConfig(({ command }) => {
  const productionBuild = command === 'build';
  return {
    root: 'web',
    define: productionBuild
      ? { 'import.meta.env.VITE_G0LITELLAMA_ORIGIN': JSON.stringify(productionDevOriginSentinel) }
      : undefined,
    plugins: [tailwindcss(), svelte(), ...(productionBuild ? [assertProductionSessionBoundary()] : [])],
    resolve: {
      alias: {
        $lib: libDirectory,
      },
    },
    build: {
      outDir: 'dist',
      emptyOutDir: true,
      // The embedded UI serves fonts from its own origin under its CSP.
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
