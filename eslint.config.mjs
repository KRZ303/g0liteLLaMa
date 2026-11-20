import babelParser from '@babel/eslint-parser';
import reactHooks from 'eslint-plugin-react-hooks';

export default [{
  files: ['web/src/**/*.{ts,tsx}'],
  languageOptions: {
    parser: babelParser,
    parserOptions: {
      requireConfigFile: false,
      babelOptions: {
        parserOpts: { plugins: ['typescript', 'jsx'] },
      },
    },
  },
  ...reactHooks.configs.flat.recommended,
}];
