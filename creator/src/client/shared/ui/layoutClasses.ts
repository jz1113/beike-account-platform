/** 全应用复用的响应式布局 class 组合 */

/** 主视图根容器 */
export const pageRoot =
  'flex-1 min-w-0 h-full overflow-hidden flex flex-col';

/** 画布式 Composer 卡片内边距（顶部与两侧保持优雅舒适，底部紧致收拢消除透明按钮大面积空隙） */
export const densityComposerPad =
  'pt-4 sm:pt-4.5 md:pt-5 xl:pt-5 px-5 sm:px-6 md:px-6.5 xl:px-7 pb-3 sm:pb-3.5 md:pb-3.5 xl:pb-4';

/** 画布式 Composer 圆角 (统一平面 2D 规范高级圆角，完全契合设计原案) */
export const densityComposerRadius =
  'rounded-[26px]';

/** 画布式 Composer 输入区最大高度 (限制在144px~176px，超出后平滑滚动，防止拉得过长) */
export const densityComposerInputMaxH =
  'max-h-36 sm:max-h-40 md:max-h-44';

/** 画布式 Composer 工具条药丸（精致紧凑圆角胶囊规范，多屏字号自适应） */
export const densityComposerPill =
  'h-8.5 sm:h-9 xl:h-9.5 text-[13.5px] sm:text-[14px] xl:text-[14.5px] px-3.5 sm:px-4';

/** 画布式 Composer 发送按钮尺寸（与胶囊按钮等高，精致对齐） */
export const densityComposerSendBtn =
  'w-8.5 h-8.5 sm:w-9 sm:h-9 xl:w-9.5 xl:h-9.5';

/** Composer 容器查询根 */
export const composerContainer = '@container/composer';
