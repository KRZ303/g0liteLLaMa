import { fileURLToPath } from 'node:url';
import tailwindcss from '@tailwindcss/vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';
import { defineConfig } from 'vite';
import { assertProductionSessionBoundary } from '../scripts/vite-session-boundary.ts';

// `$lib` mirrors the SvelteKit convention so shadcn-svelte components resolve
// the same way in Vite, svelte-check, and the TypeScript compiler.
const libDirectory = fileURLToPath(new URL('./src/lib', import.meta.url));

export default defineConfig({
  root: 'web',
  plugins: [tailwindcss(), svelte(), assertProductionSessionBoundary()],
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
});
