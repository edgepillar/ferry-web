import pluginVue from 'eslint-plugin-vue'
import {defineConfigWithVueTs, vueTsConfigs} from '@vue/eslint-config-typescript'

// Use Vue's essential checks for correctness and leave formatting to Prettier.
export default defineConfigWithVueTs(
  {
    name: 'app/files-to-lint',
    files: ['**/*.{ts,mts,tsx,vue}'],
  },
  {
    name: 'app/files-to-ignore',
    ignores: [
      '**/dist/**',
      'node_modules/**',
      // Build output, not source. public/wasm_exec.js is Go's own runtime shim,
      // copied verbatim out of the Go installation by scripts/build-wasm so it
      // always matches the compiler that produced ferry.wasm beside it. Linting
      // it would be linting the Go project, and editing it to satisfy a rule
      // would break the pairing it exists to guarantee.
      'public/wasm_exec.js',
      'public/ferry.wasm',
    ],
  },

  pluginVue.configs['flat/essential'],
  vueTsConfigs.recommended,

  {
    name: 'app/rules',
    rules: {
      // Every component here lives in src/components and is named for the one
      // thing it renders.
      'vue/multi-word-component-names': 'off',
      '@typescript-eslint/no-explicit-any': 'warn',
      'no-console': ['warn', {allow: ['warn', 'error']}],
      // Exactly one v-html in this app, and it carries the argument for why.
      'vue/no-v-html': 'warn',
      '@typescript-eslint/no-non-null-assertion': 'warn',
    },
  },
)
