import type { GenerationTask } from '@shared/contracts/generate';
import type { CanvasNode } from '../model/types';

export function applyCanvasImageBackground(
  task: Pick<GenerationTask, 'prompt' | 'imageBackground'>,
  mode: NonNullable<CanvasNode['drawing']>['backgroundMode'],
  hasReference: boolean,
) {
  if (mode === 'transparent') {
    task.imageBackground = 'transparent';
  } else if (mode === 'preserve' && hasReference) {
    task.prompt += '\n\n保留第一张参考图的原有背景、空间布局及环境光线，只对提示词要求的主体或区域进行编辑。';
  }
}
