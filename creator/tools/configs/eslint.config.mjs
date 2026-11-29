import js from '@eslint/js';
import tseslint from 'typescript-eslint';
import reactHooks from 'eslint-plugin-react-hooks';
import globals from 'globals';
import { defineConfig, globalIgnores } from 'eslint/config';

export default defineConfig([
  globalIgnores([
    '.local/**',
    'tools/build/**',
    'node_modules/**',
    'src/client/shared/api/openapi-types.ts',
  ]),
  {
    files: ['src/client/**/*.{ts,tsx}'],
    rules: {
      'no-restricted-imports': ['error', { patterns: ['node:*', '@prisma/client', '@server', '@server/*'] }],
      'max-lines': ['warn', { max: 800, skipBlankLines: true, skipComments: true }],
    },
  },
  js.configs.recommended,
  ...tseslint.configs.recommended,
  {
    files: ['src/client/**/*.{ts,tsx}'],
    languageOptions: {
      globals: globals.browser,
    },
    plugins: { 'react-hooks': reactHooks },
    rules: {
      // lint:all / lint:gate 将这些诊断交给基线检查，新增 any 和未使用变量会失败。
      // max-lines 保留两级阈值：800 行提醒、1000 行失败，不能统一改为 error。
      '@typescript-eslint/no-explicit-any': 'warn',
      '@typescript-eslint/no-unused-vars': 'warn',
      '@typescript-eslint/no-require-imports': 'off',
      'react-hooks/rules-of-hooks': 'error',
      'react-hooks/exhaustive-deps': 'warn',
      'max-lines': ['warn', { max: 800, skipBlankLines: true, skipComments: true }],
      'prefer-const': 'warn',
      'no-empty': ['error', { allowEmptyCatch: true }],
      'no-useless-escape': 'warn',
      'no-misleading-character-class': 'warn',
      'no-control-regex': 'warn',
    },
  },
  {
    files: ['**/*.test.mjs'],
    languageOptions: {
      globals: { ...globals.node, ...globals.browser },
    },
  },
  {
    files: ['tools/scripts/**/*.{js,mjs}'],
    languageOptions: {
      globals: globals.node,
    },
    rules: {
      '@typescript-eslint/no-require-imports': 'off',
      '@typescript-eslint/no-unused-vars': 'warn',
      'no-empty': ['error', { allowEmptyCatch: true }],
    },
  },
  {
    files: [
      'src/shared/domain/**/*.{ts,tsx}',
      'src/shared/contracts/**/*.{ts,tsx}',
      'tools/scripts/**/*.{js,mjs,ts}',
    ],
    languageOptions: {
      globals: globals.node,
    },
    rules: {
      '@typescript-eslint/no-require-imports': 'off',
      '@typescript-eslint/no-explicit-any': 'warn',
      '@typescript-eslint/no-unused-vars': 'warn',
      'no-empty': ['error', { allowEmptyCatch: true }],
      'no-useless-escape': 'warn',
      'no-control-regex': 'warn',
    },
  },
  {
    files: ['src/shared/domain/**/*.ts', 'src/client/features/*/model/**/*.ts'],
    ignores: ['**/*.test.ts', '**/*.test-support.ts'],
    rules: {
      'no-restricted-globals': ['error',
        { name: 'localStorage', message: '领域只接收显式数据，存储归浏览器适配器' },
        { name: 'sessionStorage', message: '领域只接收显式数据，存储归浏览器适配器' },
        { name: 'fetch', message: '领域禁止网络 I/O' },
        { name: 'process', message: '领域禁止读取运行环境' },
      ],
      'no-restricted-properties': ['error',
        { object: 'window', property: 'localStorage', message: '领域只接收显式数据，存储归浏览器适配器' },
        { object: 'window', property: 'sessionStorage', message: '领域只接收显式数据，存储归浏览器适配器' },
        { object: 'globalThis', property: 'localStorage', message: '领域只接收显式数据，存储归浏览器适配器' },
        { object: 'globalThis', property: 'sessionStorage', message: '领域只接收显式数据，存储归浏览器适配器' },
      ],
      'max-lines': ['warn', { max: 800, skipBlankLines: true, skipComments: true }],
    },
  },
  {
    files: ['src/shared/contracts/**/*.ts'],
    rules: {
      'max-lines': ['warn', { max: 800, skipBlankLines: true, skipComments: true }],
    },
  },
  {
    files: ['src/shared/domain/model-registry/**/*.ts'],
    rules: {
      'no-restricted-imports': ['error', {
        patterns: [
          {
            group: ['@shared/domain/models', '@shared/domain/models/*', '@shared/domain/media', '@shared/domain/media/*', '../models', '../models/*', '../media', '../media/*'],
            message: 'model-registry 为零上层依赖的只读模型注册层，严禁反向依赖 domain/models 或 domain/media。',
          },
        ],
      }],
    },
  },
  {
    files: ['src/shared/domain/models/**/*.ts'],
    rules: {
      'no-restricted-imports': ['error', {
        patterns: [
          {
            group: ['@shared/domain/media', '@shared/domain/media/*', '../media/*', '../../media/*', '../../../media/*'],
            message: 'domain/models 严禁依赖 domain/media；共用的静态模型元数据与规格请下沉至 domain/model-registry。',
          },
        ],
      }],
    },
  },
  {
    files: ['src/shared/domain/media/**/*.ts'],
    rules: {
      'no-restricted-imports': ['error', {
        patterns: [
          {
            group: ['@shared/domain/models', '@shared/domain/models/*', '../models/*', '../../models/*'],
            message: 'domain/media 严禁依赖 domain/models；共用的静态模型元数据与规格请从 domain/model-registry 导入。',
          },
        ],
      }],
    },
  },
  {
    files: ['src/client/shared/models/**/*.{ts,tsx}'],
    rules: {
      'no-restricted-imports': ['error', {
        patterns: [
          { group: ['node:*', '@prisma/client', '@server', '@server/*'] },
          {
            group: ['@client/shared/prompt-bar', '@client/shared/prompt-bar/*', '../prompt-bar/*', '../../prompt-bar/*'],
            message: 'client/shared/models 为底层模型状态与偏好层，严禁反向挂载 client/shared/prompt-bar UI 控件。',
          },
        ],
      }],
    },
  },
]);
