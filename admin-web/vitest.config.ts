import { fileURLToPath } from 'node:url';
import { defineConfig } from 'vitest/config';

export default defineConfig({
  resolve: {
    alias: {
      '@shell/warmWorkspaceAssets': fileURLToPath(
        new URL(
          '../creator/src/client/shared/browser/warmWorkspaceAssets.ts',
          import.meta.url,
        ),
      ),
      '@shell': fileURLToPath(
        new URL('../creator/src/shared/domain/shell', import.meta.url),
      ),
      '@': fileURLToPath(new URL('./src', import.meta.url)),
    },
  },
  test: {
    include: ['src/**/*.{test,spec}.{ts,tsx}'],
    exclude: ['**/node_modules/**', '**/dist/**', '**/e2e/**'],
  },
});
