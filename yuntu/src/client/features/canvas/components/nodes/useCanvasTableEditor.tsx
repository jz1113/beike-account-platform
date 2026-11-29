import { useCanvasNodeIssue } from '../CanvasNodeIssue';
import { describeServiceError, type ServiceMessage } from '@client/shared/i18n/serviceError';
import { useI18n } from '@client/shared/i18n';
import { useEffect, useRef, useState } from 'react';
import { getMultimodalClientOverrides } from '@client/shared/api/gatewayClient';
import { DEFAULT_MULTIMODAL_MODEL_ID } from '@shared/domain/models/modelCatalog';
import { buildQuickCanvasNode } from "../../application/canvasQuickNode";
import { loadCanvasChatModels, resolveCanvasChatModel } from "../../application/canvasNodeFactory";
import { requestCanvasText } from "../../application/canvasTextRequest";
import { saveCanvasProjects, useCanvasStore } from '../../store/useCanvasStore';
import type { CanvasNode } from '../../model/types';

export interface CanvasTableEditorProps {
  node: CanvasNode;
  nodes: CanvasNode[];
  projectId: string;
  selected?: boolean;
  updateNode: (projectId: string, nodeId: string, patch: Partial<CanvasNode>) => void;
}

const DEFAULT_HEADERS = [
  'canvasFields.timeRange', 'canvasFields.shotType', 'canvasNodes.script.visualDescription',
  'canvasFields.visualTech', 'canvasFields.soundNarration',
] as const;

function parseTabContent(content?: string): string[][] {
  if (!content) return [['', ''], ['', '']];
  const parsed = content.split('\n').map((line) => line.split('\t'));
  return parsed.length > 0 ? parsed : [['', '']];
}

function splitUpstreamTextToRows(upstreamText: string, mode: 'organize' | 'generate-list'): string[][] {
  const cleanLines = upstreamText
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter(Boolean);
  if (cleanLines.length === 0) return [['', '']];
  if (mode === 'generate-list') {
    return cleanLines.map((line, index) => [`#${index + 1}`, line]);
  }
  return cleanLines.map((line, index) => {
    if (line.includes('\t')) return line.split('\t');
    if (line.includes('|')) {
      const cells = line
        .split('|')
        .map((c) => c.trim())
        .filter(Boolean);
      if (cells.length >= 2) return cells;
    }
    const parts = line.split(/[：:——]/);
    if (parts.length >= 2) {
      return [parts[0].trim(), parts.slice(1).join('：').trim()];
    }
    return [`${index + 1}`, line];
  });
}

export function useCanvasTableEditor({ node, nodes, projectId, selected = false, updateNode }: CanvasTableEditorProps) {
  const { t } = useI18n();
  const headers = DEFAULT_HEADERS.map(key => t(key));
  const anchor = useRef<HTMLDivElement>(null);
  const [tableMode, setTableMode] = useState<'organize' | 'generate-list'>('organize');
  const [viewMode, setViewMode] = useState<'table' | 'markdown'>('table');
  const [customPrompt, setCustomPrompt] = useState(node.textPrompt || '');
  const [autoRowHeight, setAutoRowHeight] = useState(false);
  const [availableModels, setAvailableModels] = useState(loadCanvasChatModels);
  const [busy, setBusy] = useState(false);
  const [failure, setError] = useState<ServiceMessage>();
  useCanvasNodeIssue(failure);

  useEffect(() => {
    const refresh = () => setAvailableModels(loadCanvasChatModels());
    window.addEventListener('models_updated', refresh);
    window.addEventListener('modality_models_updated', refresh);
    return () => {
      window.removeEventListener('models_updated', refresh);
      window.removeEventListener('modality_models_updated', refresh);
    };
  }, []);

  const rows = parseTabContent(node.content);
  const columns = rows.reduce((width, row) => Math.max(width, row.length), 2);

  const upstreamNodes = (node.referenceNodeIds ?? [])
    .map((id) => nodes.find((item) => item.id === id))
    .filter((item): item is CanvasNode => Boolean(item));
  const upstreamText = upstreamNodes
    .filter((item) => item.type === 'prompt' || item.type === 'note')
    .map((item) => item.content?.trim())
    .filter(Boolean)
    .join('\n\n');

  const matchedModel = resolveCanvasChatModel(
    availableModels,
    node.textModel,
    upstreamNodes.find((s) => s.textModel)?.textModel,
  );
  const selectedModel = matchedModel?.id || node.textModel || availableModels[0]?.id || DEFAULT_MULTIMODAL_MODEL_ID;
  const upstreamModel = matchedModel?.modelId || selectedModel;

  const save = (next: string[][]) =>
    updateNode(projectId, node.id, {
      content: next.map((row) => row.join('\t')).join('\n'),
    });

  const exportCsv = () => {
    const csv = rows
      .map((row) =>
        Array.from({ length: columns }, (_, col) => {
          const cell = row[col] || '';
          const safe = /^[\s]*[=+\-@]/.test(cell) ? "'" + cell : cell;
          return '"' + safe.replaceAll('"', '""') + '"';
        }).join(','),
      )
      .join('\r\n');
    const url = URL.createObjectURL(new Blob(['\ufeff', csv], { type: 'text/csv;charset=utf-8' }));
    const link = document.createElement('a');
    link.href = url;
    link.download = (node.title || '表格') + '.csv';
    link.click();
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
  };

  const handleQuickLineSplit = () => {
    if (busy || node.layerLocked) return;
    const sourceText = upstreamText || node.content?.trim() || '';
    if (!sourceText) {
      setError({ key: 'canvasNodes.script.tableNeedsText' });
      return;
    }
    setError(undefined);
    save(splitUpstreamTextToRows(sourceText, tableMode));
  };

  const handleSmartParse = async () => {
    if (busy || node.layerLocked) return;
    const sourceText = upstreamText || node.content?.trim() || customPrompt.trim();
    if (!sourceText) {
      setError({ key: 'canvasNodes.script.tableNeedsInstructions' });
      return;
    }
    setError(undefined);
    if (!selectedModel) {
      save(splitUpstreamTextToRows(sourceText, tableMode));
      return;
    }
    setBusy(true);
    const controller = new AbortController();
    try {
      const instruction =
        tableMode === 'generate-list'
          ? '把以下内容整理为结构化生图提示词列表。只返回 JSON：{"rows":[["序号","画面提示词","补充要求"]]}。'
          : '把以下内容整理为结构化分镜或信息表格。只返回 JSON：{"rows":[["列1","列2","列3"]]}。';
      const overrides = getMultimodalClientOverrides(selectedModel);
      const activeEffort =
        node.textReasoningEffort && node.textReasoningEffort !== 'auto'
          ? node.textReasoningEffort === 'xhigh' || node.textReasoningEffort === 'max'
            ? 'high'
            : node.textReasoningEffort
          : undefined;
      const data = await requestCanvasText(
        () => ({
          model: upstreamModel,
          messages: [
            {
              role: 'user',
              content: [
                {
                  type: 'text',
                  text: `${instruction}\n${customPrompt.trim() ? `补充要求：${customPrompt.trim()}\n` : ''}\n内容：\n${sourceText.slice(0, 12000)}`,
                },
              ],
            },
          ],
          ...overrides,
          ...(activeEffort ? { reasoning_effort: activeEffort } : {}),
        }),
        {
          usageModel: selectedModel,
          projectId,
          nodeId: node.id,
          runId: crypto.randomUUID(),
          previousOperationId: node.textOperationId,
          recoveryOnly: node.textRecoveryRequired,
          onOperation: async (id) => {
            updateNode(projectId, node.id, { textOperationId: id, textRecoveryRequired: true });
            await saveCanvasProjects();
          },
        },
        controller.signal,
      );
      updateNode(projectId, node.id, { textRecoveryRequired: false });
      const choices = data.choices as Array<{ message?: { content?: unknown } }> | undefined;
      const raw = typeof data.text === 'string' ? data.text : String(choices?.[0]?.message?.content || '');
      const cleaned = raw.trim().replace(/^\x60\x60\x60(?:json)?\s*|\s*\x60\x60\x60$/gi, '');
      const parsed = JSON.parse(cleaned) as { rows?: unknown[][] };
      if (Array.isArray(parsed.rows) && parsed.rows.length > 0) {
        const nextRows = parsed.rows.map((r) =>
          Array.isArray(r) ? r.map((cell) => String(cell ?? '').replace(/[\t\r\n]/g, ' ')) : [String(r ?? '')],
        );
        save(nextRows);
      } else {
        save(splitUpstreamTextToRows(sourceText, tableMode));
      }
    } catch (error) {
      if (error instanceof Error && ('submissionRejected' in error || 'submissionSettled' in error)) {
        updateNode(projectId, node.id, { textRecoveryRequired: false });
      }
      setError(describeServiceError(error, 'canvasNodes.script.tableFailed'));
    } finally {
      setBusy(false);
    }
  };

  const handleBatchSpawnDrawing = () => {
    const validRows = rows.filter((r) => r.some((cell) => cell.trim()));
    if (validRows.length === 0) return;
    const store = useCanvasStore.getState();
    const baseRightX = Math.round(node.x + (node.width || 480) + 96);
    validRows.forEach((row, idx) => {
      const promptText = row.filter((c) => c.trim()).join(' · ');
      const created = buildQuickCanvasNode(
        'image-generation',
        { x: baseRightX + (idx % 3) * 300, y: Math.round(node.y + Math.floor(idx / 3) * 300) },
        { referenceNodeIds: [node.id] },
      );
      store.addNode(projectId, {
        ...created,
        defaultTitleKind: null,
        title: `列表 #${idx + 1}`,
        content: promptText,
      });
    });
  };

  const pillGroup = 'flex items-center gap-0.5 rounded-lg bg-black/[0.05] p-0.5 dark:bg-white/[0.06]';
  const pillBtn = (active: boolean) =>
    `rounded-md px-2.5 py-0.5 text-[11px] font-medium transition-colors cursor-pointer ${
      active
        ? 'bg-white text-zinc-900 shadow-xs dark:bg-white/15 dark:text-zinc-100'
        : 'text-zinc-500 hover:text-zinc-800 dark:text-zinc-400 dark:hover:text-zinc-200'
    }`;
  const smallActionBtn =
    'flex h-6.5 items-center gap-1 rounded-md px-2 text-[11px] text-zinc-600 transition-colors hover:bg-black/[0.05] hover:text-zinc-900 disabled:opacity-40 dark:text-zinc-300 dark:hover:bg-white/[0.08] dark:hover:text-zinc-100 cursor-pointer';

  return {
    node, t, selected, pillGroup, setViewMode, pillBtn, viewMode,
    rows, save, columns, smallActionBtn, setAutoRowHeight, exportCsv, handleBatchSpawnDrawing,
    anchor, upstreamText, handleQuickLineSplit, busy, handleSmartParse, headers,
    autoRowHeight, setTableMode, tableMode, upstreamNodes, customPrompt, setCustomPrompt, updateNode,
    projectId, availableModels, selectedModel, upstreamModel,
  };
}
