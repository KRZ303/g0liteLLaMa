import type { Plugin } from 'vite';

const productionDevOriginSentinel = 'http://production-must-not-use-dev-origin.invalid';

export function assertProductionSessionBoundary(): Plugin {
  return {
    name: 'assert-production-session-boundary',
    apply: 'build',
    config: () => ({
      define: {
        'import.meta.env.VITE_G0LITELLAMA_ORIGIN': JSON.stringify(productionDevOriginSentinel),
      },
    }),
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
