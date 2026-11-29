import { expect, it } from 'vitest';
import { boundaryViolations, findFeatureDirectoryCycles } from './boundary-rules.mjs';

it.each([
  ['src/client/shared/api/helper.ts', 'src/client/app/routes.ts', '@client/app/routes', 'shared-no-app'],
  ['src/client/shared/api/helper.ts', 'src/client/features/canvas/model/scene.ts', '@client/features/canvas/model/scene', 'shared-no-features'],
  ['src/client/shared/api/helper.ts', 'src/client/store/preferences.ts', '@client/store/preferences', 'shared-no-store'],
  ['src/shared/domain/helper.ts', 'src/client/app/routes.ts', '@client/app/routes', 'shared-no-runtime'],
  ['src/shared/data/helper.ts', 'src/backend/internal/assistant/assistantTools.json', '../../../backend/internal/assistant/assistantTools.json', 'shared-no-runtime'],
  ['src/shared/contracts/helper.ts', 'src/shared/domain/helper.ts', '../domain/helper', 'contracts-stay-thin'],
  ['src/shared/domain/helper.ts', 'src/shared/contracts/helper.ts', '../contracts/helper', 'domain-is-independent'],
])('rejects upward and cross-layer imports from %s to %s', (from, to, specifier, rule) => {
  expect(boundaryViolations(from, to, specifier)).toContain(rule);
});

it.each([
  'src/client/shared/api/helper.ts',
  'src/shared/domain/helper.ts',
  'src/shared/contracts/helper.ts',
  'src/shared/data/helper.ts',
])('keeps %s independent of the current backend tree', from => {
  expect(boundaryViolations(from, 'src/backend/internal/config/generated.ts', '../../../backend/internal/config/generated'))
    .toContain('browser-safe');
});

it.each(['node:fs', 'fs/promises', '@prisma/client', 'prisma', 'sharp', 'aws-sdk', '@aws-sdk/client-sts', '@aws-sdk/client-s3/subpath'])(
  'rejects server dependency %s from browser code', specifier => {
    expect(boundaryViolations('src/client/shared/api/helper.ts', '', specifier)).toContain('browser-safe');
    expect(boundaryViolations('src/shared/domain/helper.ts', '', specifier)).toContain('browser-safe');
  },
);

it.each(['react', 'react/jsx-runtime', 'react-dom/client'])('keeps domain independent of %s', specifier => {
  expect(boundaryViolations('src/shared/domain/helper.ts', '', specifier)).toContain('domain-no-react');
});

it.each([
  'src/client/features/canvas/components/CanvasHeader.tsx',
  'src/client/features/canvas/hooks/useCanvas.ts',
  'src/client/features/canvas/views/CanvasView.tsx',
  'src/client/features/canvas/pages/CanvasPage.tsx',
  'src/client/features/canvas/CanvasWorkspaceView.tsx',
])('prevents model code from importing feature UI at %s', to => {
  expect(boundaryViolations('src/client/features/canvas/model/scene.ts', to, to)).toContain('feature-model-no-ui');
});

it.each([
  ['src/client/features/canvas/model/scene.ts', 'src/client/features/canvas/model/nodes.ts', './nodes'],
  ['src/client/features/canvas/hooks/useCanvas.ts', 'src/client/shared/hooks/useModalDialog.ts', '@client/shared/hooks/useModalDialog'],
  ['src/client/features/canvas/CanvasWorkspaceView.tsx', 'src/client/features/canvas/model/scene.ts', './model/scene'],
  ['src/shared/domain/helper.ts', 'src/shared/domain/models/catalog.ts', './models/catalog'],
  ['src/shared/contracts/helper.ts', 'node_modules/zod/index.d.ts', 'zod'],
  ['src/client/shared/components/Button.tsx', 'node_modules/react/index.d.ts', 'react'],
])('preserves permitted dependencies from %s to %s', (from, to, specifier) => {
  expect(boundaryViolations(from, to, specifier)).toEqual([]);
});

it('does not let a cross-feature exemption bypass model-to-UI restrictions', () => {
  const from = 'src/client/features/canvas/model/scene.ts';
  const to = 'src/client/features/settings/SettingsView.tsx';
  expect(boundaryViolations(from, to, to)).toContain('cross-feature:canvas->settings');
  expect(boundaryViolations(from, to, to, new Set(['canvas->settings']))).toEqual(['feature-model-no-ui']);
});

it.each([
 'src/client/features/canvas/application/runner.ts',
 'src/client/features/canvas/api/client.ts',
 'src/client/features/canvas/store/state.ts',
])('rejects feature model runtime dependency %s', to => {
 expect(boundaryViolations('src/client/features/canvas/model/scene.ts', to, to)).toContain('feature-model-no-runtime');
});
it('rejects transport and browser adapters from feature models', () => {
 expect(boundaryViolations('src/client/features/canvas/model/scene.ts', 'src/client/shared/api/apiClient.ts', '@client/shared/api/apiClient')).toContain('feature-model-no-adapters');
});

it.each([
  ['src/shared/domain/model-registry/modelRegistry.ts', 'src/shared/domain/models/modelCatalog.ts', '../models/modelCatalog', 'model-registry-leaf-only'],
  ['src/shared/domain/model-registry/imageModelSpecs.ts', 'src/shared/domain/media/drawing.ts', '@shared/domain/media/drawing', 'model-registry-leaf-only'],
  ['src/shared/domain/models/modelCatalog.ts', 'src/shared/domain/media/drawing.ts', '@shared/domain/media/drawing', 'domain-models-media-acyclic'],
  ['src/shared/domain/media/video.ts', 'src/shared/domain/models/modelCatalog.ts', '@shared/domain/models/modelCatalog', 'domain-models-media-acyclic'],
  ['src/client/shared/models/modalityPreferences.ts', 'src/client/shared/prompt-bar/controls/PromptBarModelPickerModal.tsx', '@client/shared/prompt-bar/controls/PromptBarModelPickerModal', 'shared-models-no-prompt-bar'],
])('locks model-registry, domain/models-media, and shared/models-prompt-bar boundaries (%s -> %s)', (from, to, specifier, rule) => {
  expect(boundaryViolations(from, to, specifier)).toContain(rule);
});

it('reports exact participating edges in sibling-directory cycles without a file-level cycle', () => {
  const base = 'src/client/features/canvas/components';
  const edges = [
    [`${base}/nodes/CanvasNode.tsx`, `${base}/stage/StageActions.ts`],
    [`${base}/stage/CanvasStage.tsx`, `${base}/nodes/NodeProps.ts`],
    [`${base}/stage/Overlay.tsx`, `${base}/nodes/NodeEvents.ts`],
    [`${base}/stage/Overlay.tsx`, `${base}/tools/CropForm.tsx`],
  ];
  expect(findFeatureDirectoryCycles(edges).map(({ from, to }) => [from, to])).toEqual(edges.slice(0, 3));
});

it('finds three-directory cycles independently at each feature depth', () => {
  const base = 'src/client/features/canvas';
  const edges = [
    [`${base}/application/save.ts`, `${base}/store/graph.ts`],
    [`${base}/store/graph.ts`, `${base}/hooks/graph.ts`],
    [`${base}/hooks/autosave.ts`, `${base}/application/load.ts`],
    [`${base}/components/stage/index.ts`, `${base}/components/nodes/graph.ts`],
  ];
  expect(findFeatureDirectoryCycles(edges).map(({ source, target }) => [source, target])).toEqual([
    [`${base}/application`, `${base}/store`],
    [`${base}/store`, `${base}/hooks`],
    [`${base}/hooks`, `${base}/application`],
  ]);
});
