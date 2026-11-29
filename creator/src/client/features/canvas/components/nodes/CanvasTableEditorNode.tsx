import { CanvasTextReferenceTile } from '../prompt/CanvasTextReferenceTile';
import { isTextSource } from '../../model/canvasGraph';
import { canvasNodeTitle } from "../../application/canvasNodeTitle";
import {
  AlignLeft,
  ArrowUp,
  ChevronsUpDown,
  Download,
  LayoutGrid,
  ListOrdered,
  Loader2,
  Plus,
  RefreshCw,
  Table2,
  Trash2,
} from 'lucide-react';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import { PromptBarReasoningPill } from '@client/shared/prompt-bar/controls/PromptBarReasoningPill';
import { dispatchHighlightRef } from "../../application/canvasHighlight";
import { CanvasDrawingEditor, CanvasEditorExpandButton } from '../editor/CanvasNodeMenu';
import { CanvasModelPicker } from '../tools/CanvasModelControls';
import { useCanvasTableEditor } from "./useCanvasTableEditor";
import type { CanvasTableEditorProps } from "./useCanvasTableEditor";

function toMarkdownTable(rows: string[][], columns: number, headers: string[]): string {
  const head = Array.from({ length: columns }, (_, idx) => headers[idx] || `列 ${idx + 1}`);
  const divider = head.map(() => '---');
  const body = rows.map((row) =>
    Array.from({ length: columns }, (_, col) => (row[col] || '').replace(/\|/g, '\\|').trim()),
  );
  return [
    `| ${head.join(' | ')} |`,
    `| ${divider.join(' | ')} |`,
    ...body.map((r) => `| ${r.join(' | ')} |`),
  ].join('\n');
}

export function CanvasTableEditorNode(props: CanvasTableEditorProps) {
  const {
    node, t, selected, pillGroup, setViewMode, pillBtn, viewMode,
    rows, save, columns, smallActionBtn, setAutoRowHeight, exportCsv, handleBatchSpawnDrawing,
    anchor, upstreamText, handleQuickLineSplit, busy, handleSmartParse, headers,
    autoRowHeight, setTableMode, tableMode, upstreamNodes, customPrompt, setCustomPrompt, updateNode,
    projectId, availableModels, selectedModel, upstreamModel,
  } = useCanvasTableEditor(props);

  return (
    <section
      aria-label={canvasNodeTitle(node, t) || t('canvas.nodeMenu.table.label')}
      style={{ height: node.height || 340 }}
      className="pointer-events-auto relative flex w-full flex-col select-none"
    >
      {/* 节点顶部小标题 */}
      <header className="pointer-events-none absolute -top-6 left-0.5 z-20 flex items-center gap-1.5 text-xs text-zinc-500 dark:text-zinc-400">
        <Table2 size={14} className="shrink-0 text-zinc-400" />
        <span className="font-medium text-zinc-700 dark:text-zinc-300">{canvasNodeTitle(node, t) || t('canvas.nodeMenu.table.label')}</span>
      </header>

      {/* 选中时顶部悬浮胶囊工具栏 */}
      {selected && (
        <div
          role="toolbar"
          aria-label={t('canvasNodes.script.tableToolbar')}
          data-tapnow-float-toolbar=""
          data-canvas-pin-toolbar=""
          onMouseDown={(e) => e.stopPropagation()}
          onClick={(e) => e.stopPropagation()}
          className="absolute bottom-full left-1/2 z-[120] mb-9 flex -translate-x-1/2 items-center gap-1 rounded-full border border-zinc-200 dark:border-white/10 bg-[#f6f6f6] dark:bg-[#262626]/92 px-2 py-1 shadow-[0_12px_32px_rgba(0,0,0,0.45)] backdrop-blur-md whitespace-nowrap"
        >
          <div className={pillGroup}>
            <button type="button" onClick={() => setViewMode('table')} className={pillBtn(viewMode === 'table')}>
              {t('canvasNodes.script.table')}
            </button>
            <button type="button" onClick={() => setViewMode('markdown')} className={pillBtn(viewMode === 'markdown')}>
              Markdown
            </button>
          </div>
          <span className="mx-0.5 h-3.5 w-px bg-black/10 dark:bg-white/10" />
          <button
            type="button"
            disabled={node.layerLocked || rows.length >= 100}
            onClick={() => save([...rows, Array<string>(columns).fill('')])}
            className={smallActionBtn}
          >
            <Plus className="h-3.5 w-3.5" />
            <span>{t('canvasNodes.script.addRow')}</span>
          </button>
          <button
            type="button"
            disabled={node.layerLocked || columns >= 20}
            onClick={() => save(rows.map((row) => Array.from({ length: columns + 1 }, (_, index) => row[index] || '')))}
            className={smallActionBtn}
          >
            <Plus className="h-3.5 w-3.5" />
            <span>{t('canvasNodes.script.addColumn')}</span>
          </button>
          <button
            type="button"
            onClick={() => setAutoRowHeight((v) => !v)}
            title={t('canvasNodes.script.autoRowHeight')}
            className={smallActionBtn}
          >
            <ChevronsUpDown className="h-3.5 w-3.5" />
          </button>
          <button type="button" onClick={exportCsv} title={t('canvasNodes.script.exportCsv')} className={smallActionBtn}>
            <Download className="h-3.5 w-3.5" />
            <span>{t('canvasNodes.script.exportCsv')}</span>
          </button>
          <button
            type="button"
            onClick={handleBatchSpawnDrawing}
            title={t('canvasNodes.script.drawByRowHint')}
            className={smallActionBtn}
          >
            <LayoutGrid className="h-3.5 w-3.5" />
            <span>{t('canvasNodes.script.drawByRow')}</span>
          </button>
        </div>
      )}

      {/* 画布卡片主体（可直接在标题区与边框区域拖拽移动节点） */}
      <div
        ref={anchor}
        data-testid="drawing-preview"
        className={`flex h-full min-h-0 w-full flex-col overflow-hidden rounded-[18px] border bg-white text-zinc-800 transition-shadow dark:bg-[#1f1f1f] dark:text-zinc-200 cursor-grab active:cursor-grabbing ${
          selected
            ? 'border-neutral-500 shadow-[0_0_0_1px_rgba(115,115,115,0.35),0_18px_42px_rgba(0,0,0,0.25)] dark:border-neutral-400'
            : 'border-slate-200/90 dark:border-white/[0.1] shadow-[0_10px_28px_rgba(15,23,42,0.08)] dark:shadow-[0_12px_32px_rgba(0,0,0,0.42)]'
        }`}
      >
        {/* 卡片内部顶栏（不拦截拖拽，仅按钮拦截） */}
        <div
          className="flex shrink-0 items-center justify-between gap-2 border-b border-black/[0.06] px-3.5 py-2.5 dark:border-white/[0.07]"
          data-table-editor-prompt=""
        >
          <div className="flex min-w-0 items-center gap-2">
            {upstreamText ? (
              <span className="inline-flex items-center gap-1 rounded-md border border-emerald-500/25 bg-emerald-500/10 px-2 py-0.5 text-[11px] font-medium text-emerald-700 dark:text-emerald-300">
                <AlignLeft size={11} />
                <span>{t('canvasNodes.script.upstreamText')}</span>
              </span>
            ) : (
              <span className="truncate text-xs font-medium text-zinc-600 dark:text-zinc-300">{t('canvasNodes.script.tableSummary')}</span>
            )}
            <span className="rounded-md bg-black/[0.04] px-2 py-0.5 text-[10px] tabular-nums text-zinc-500 dark:bg-white/[0.06] dark:text-zinc-400">
              {t('canvasNodes.script.dimensions', { rows: rows.length, columns })}
            </span>
          </div>

          <div
            className="flex items-center gap-1"
            data-table-editor-controls=""
            onMouseDown={(e) => e.stopPropagation()}
          >
            {upstreamText && (
              <button
                type="button"
                onClick={handleQuickLineSplit}
                title={t('canvasNodes.script.splitRowsHint')}
                className={smallActionBtn}
              >
                <ListOrdered className="h-3.5 w-3.5" />
                <span>{t('canvasNodes.script.splitRows')}</span>
              </button>
            )}
            {!selected && (
              <button
                type="button"
                disabled={Boolean(node.layerLocked || busy)}
                onClick={() => void handleSmartParse()}
                aria-label={t('canvasNodes.script.parseTable')}
                className={smallActionBtn}
              >
                {busy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <RefreshCw className="h-3.5 w-3.5" />}
                <span>{t('canvasNodes.script.organize')}</span>
              </button>
            )}
          </div>
        </div>

        {/* 表格 / Markdown 主体区域 */}
        <div
          className="flex min-h-0 flex-1 flex-col overflow-auto px-2.5 py-1.5"
          onWheel={(event) => {
            if (selected) event.stopPropagation();
          }}
        >
          {viewMode === 'markdown' ? (
            <pre
              onMouseDown={(e) => e.stopPropagation()}
              className="min-h-[80px] shrink-0 whitespace-pre-wrap rounded-xl bg-black/[0.02] p-3 font-mono text-[11px] leading-relaxed text-zinc-700 dark:bg-white/[0.03] dark:text-zinc-300 cursor-text"
            >
              {toMarkdownTable(rows, columns, headers)}
            </pre>
          ) : (
            <table className="w-full border-collapse text-xs">
              <thead className="sticky top-0 z-[1] bg-white dark:bg-[#1f1f1f]">
                <tr>
                  <th
                    scope="col"
                    className="w-8 border-b border-black/[0.06] px-1 py-1.5 text-center text-[10px] font-normal text-zinc-400 dark:border-white/[0.06] dark:text-zinc-500"
                  >
                    #
                  </th>
                  {Array.from({ length: columns }, (_, col) => (
                    <th
                      scope="col"
                      key={col}
                      className="border-b border-black/[0.06] px-2 py-1.5 text-left text-[10px] font-medium tracking-wide text-zinc-400 dark:border-white/[0.06] dark:text-zinc-500"
                    >
                      {headers[col] ? `${col + 1} · ${headers[col]}` : t('canvasNodes.script.columnNumber', { column: col + 1 })}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {rows.map((row, rowIndex) => (
                  <tr
                    key={rowIndex}
                    className="group/row transition-colors hover:bg-black/[0.015] dark:hover:bg-white/[0.02]"
                  >
                    <th
                      scope="row"
                      className="border-b border-black/[0.06] px-1 py-1.5 text-center font-normal text-zinc-400 dark:border-white/[0.06] dark:text-zinc-500"
                    >
                      <span className="text-[10px] tabular-nums group-hover/row:hidden">{rowIndex + 1}</span>
                      <button
                        type="button"
                        disabled={node.layerLocked || rows.length <= 1}
                        onMouseDown={(e) => e.stopPropagation()}
                        onClick={() => save(rows.filter((_, idx) => idx !== rowIndex))}
                        title={t('canvasNodes.script.deleteRow')}
                        className="hidden rounded p-0.5 text-zinc-400 hover:text-red-400 group-hover/row:inline-flex cursor-pointer"
                      >
                        <Trash2 className="h-3 w-3" />
                      </button>
                    </th>
                    {Array.from({ length: columns }, (_, col) => (
                      <td
                        key={col}
                        className="border border-black/[0.06] p-0.5 align-top dark:border-white/[0.06]"
                      >
                        <input
                          aria-label={t('canvasNodes.script.cellNumber', { row: rowIndex + 1, column: col + 1 })}
                          value={row[col] || ''}
                          readOnly={node.layerLocked}
                          placeholder={headers[col] || t('canvasNodes.script.columnNumber', { column: col + 1 })}
                          onMouseDown={(e) => e.stopPropagation()}
                          className={`w-full min-w-[92px] rounded bg-transparent px-2 text-[11px] text-zinc-800 outline-none placeholder:text-zinc-400/50 focus:bg-black/[0.02] focus:outline focus:outline-[#edb699] dark:text-zinc-200 dark:placeholder:text-zinc-600 dark:focus:bg-white/[0.03] ${
                            autoRowHeight ? 'py-2.5' : 'py-1.5'
                          }`}
                          onChange={(event) => {
                            const value = event.target.value.replace(/[\t\r\n]/g, ' ');
                            save(
                              rows.map((line, index) =>
                                index === rowIndex
                                  ? Array.from({ length: columns }, (_, cell) =>
                                      cell === col ? value : line[cell] || '',
                                    )
                                  : line,
                              ),
                            );
                          }}
                        />
                      </td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      </div>

      {/* 选中时底部浮动的 AI 智能整理与模型面板 */}
      {selected && (
        <CanvasDrawingEditor
          anchor={anchor}
          aria-label={t('canvasNodes.script.aiOrganize')}
          className="rounded-[22px] border border-slate-200/90 dark:border-white/[0.08] bg-white/98 dark:bg-[#1b1b1e]/98 px-5 pt-4 pb-3.5 shadow-[0_18px_48px_rgba(15,23,42,0.14)] dark:shadow-[0_20px_50px_rgba(0,0,0,0.75)] text-slate-700 dark:text-zinc-100 backdrop-blur-xl"
          onMouseDown={(e) => e.stopPropagation()}
          onClick={(e) => e.stopPropagation()}
          onKeyDown={(e) => e.stopPropagation()}
        >
          {/* 顶栏：整理 / 生成列表切换 + 上游连接素材 + 快速操作 */}
          <div className="mb-2.5 flex flex-wrap items-center justify-between gap-2 border-b border-slate-100 pb-2.5 dark:border-white/[0.08]">
            <div className="flex flex-wrap items-center gap-1.5">
              <div className={pillGroup}>
                <button
                  type="button"
                  onClick={() => setTableMode('organize')}
                  className={pillBtn(tableMode === 'organize')}
                >
                  {t('canvasNodes.script.aiOrganize')}
                </button>
                <button
                  type="button"
                  onClick={() => setTableMode('generate-list')}
                  className={pillBtn(tableMode === 'generate-list')}
                >
                  {t('canvasNodes.script.generatePromptList')}
                </button>
              </div>

              {upstreamNodes.map((up) => up.imageUrl && (
                <img
                  key={up.id}
                  src={proxyMediaUrl(up.imageUrl)}
                  alt={up.title || t('canvasNodes.script.referenceImage')}
                  onMouseEnter={() => dispatchHighlightRef(up.id)}
                  onMouseLeave={() => dispatchHighlightRef(null)}
                  className="h-6 w-6 shrink-0 rounded-md object-cover"
                />
              ))}
              {upstreamNodes.filter(isTextSource).map((source, index) => (
                <CanvasTextReferenceTile key={source.id} source={source} index={index + 1} />
              ))}
            </div>

            <div className="flex items-center gap-1">
              <button
                type="button"
                disabled={Boolean(node.layerLocked || busy)}
                onClick={handleQuickLineSplit}
                title={t('canvasNodes.script.splitRowsLocal')}
                className={smallActionBtn}
              >
                <ListOrdered className="h-3.5 w-3.5" />
                <span>{t('canvasNodes.script.quickSplitRows')}</span>
              </button>
              <button
                type="button"
                onClick={handleBatchSpawnDrawing}
                title={t('canvasNodes.script.drawByRowHint')}
                className={smallActionBtn}
              >
                <LayoutGrid className="h-3.5 w-3.5" />
                <span>{t('canvasNodes.script.drawByRow')}</span>
              </button>
              <CanvasEditorExpandButton />
            </div>
          </div>

          {/* 中部：自定义表格整理 / 列表生成要求 */}
          <div data-canvas-editor-body="" className="mb-2.5">
            <textarea
              data-table-editor-textarea=""
              aria-label={t(tableMode === 'generate-list' ? 'canvasNodes.script.listPrompt' : 'canvasNodes.script.organizePrompt')}
              value={customPrompt}
              onChange={(e) => {
                setCustomPrompt(e.target.value);
                updateNode(projectId, node.id, { textPrompt: e.target.value });
              }}
              placeholder={
                tableMode === 'generate-list'
                  ? t('canvasNodes.script.listPrompt')
                  : t('canvasNodes.script.organizePrompt')
              }
              rows={2}
              className="w-full resize-none rounded-xl border border-black/[0.06] bg-black/[0.015] p-2.5 text-[14px] leading-relaxed text-zinc-800 outline-none placeholder:text-zinc-400 dark:border-white/[0.06] dark:bg-white/[0.02] dark:text-zinc-100 dark:placeholder:text-zinc-500"
            />
          </div>

          {/* 表格模型选项与设置页的多模态配置共用。 */}
          <div data-node-header-toolbar="" className="flex flex-wrap items-center justify-between gap-2 pt-1">
            <div className="flex flex-wrap items-center gap-1.5">
              <CanvasModelPicker modality="chat"
                label={t('canvasNodes.script.tableModel')}
                models={availableModels}
                value={selectedModel}
                disabled={Boolean(node.layerLocked || busy)}
                onChange={(val) => updateNode(projectId, node.id, { textModel: val })}
              />
              <PromptBarReasoningPill
                assistantModel={upstreamModel}
                isUp={true}
                value={node.textReasoningEffort}
                onChange={(effort) => updateNode(projectId, node.id, { textReasoningEffort: effort })}
                disabled={Boolean(node.layerLocked || busy)}
              />
            </div>

            <button
              type="button"
              disabled={Boolean(node.layerLocked || busy)}
              onClick={() => void handleSmartParse()}
              title={tableMode === 'generate-list' ? t('canvasNodes.script.generateListHint') : t('canvasNodes.script.aiOrganizeHint')}
              aria-label={t('canvasNodes.script.parseTable')}
              className={`flex h-9 w-9 shrink-0 items-center justify-center rounded-full transition-colors cursor-pointer ${
                !node.layerLocked && !busy
                  ? 'bg-zinc-900 text-white hover:bg-zinc-700 dark:bg-white dark:text-zinc-900 dark:hover:bg-zinc-200'
                  : 'bg-zinc-200 text-zinc-400 dark:bg-white/10 dark:text-zinc-600 cursor-not-allowed'
              }`}
            >
              {busy ? <Loader2 className="h-4 w-4 animate-spin" /> : <ArrowUp className="h-4.5 w-4.5" strokeWidth={2.4} />}
            </button>
          </div>
        </CanvasDrawingEditor>
      )}
    </section>
  );
}
