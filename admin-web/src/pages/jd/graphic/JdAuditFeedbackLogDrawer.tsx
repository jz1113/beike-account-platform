import {
  CheckCircleOutlined,
  DownloadOutlined,
  ExclamationCircleOutlined,
  ReloadOutlined,
  SearchOutlined,
} from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import {
  Button,
  Drawer,
  Empty,
  Flex,
  Input,
  Segmented,
  Space,
  Spin,
  Tag,
  Typography,
  theme,
} from 'antd';
import dayjs from 'dayjs';
import React, { useMemo, useState } from 'react';
import { jdApi } from '@/services/manage/jd';
import type {
  JdAuditDeletedMedia,
  JdAuditFeedback,
} from '@/services/manage/types';

const { Text } = Typography;

export interface JdAuditFeedbackLogDrawerProps {
  open: boolean;
  onClose: () => void;
}

type LogFilterMode = 'all' | 'deleted' | 'reject';

const ACTION_META: Record<string, { label: string; color: string }> = {
  single_delete: { label: '单图删除', color: 'volcano' },
  reject: { label: '审核驳回', color: 'red' },
  asset_delete: { label: '永删资产', color: 'magenta' },
  content_delete: { label: '整篇删除', color: 'orange' },
  sku_image_delete: { label: '剔除商品图', color: 'gold' },
};

const SCOPE_LABELS: Record<string, string> = {
  post_panel: '成片单图',
  post_full: '整篇成片',
  visual_asset: '动作/资产',
  scene_group: '空镜视角',
  sku_image: 'SKU参考图',
};

function formatCsvCell(val: unknown): string {
  const s = String(val ?? '').replace(/\r?\n/g, ' ');
  return `"${s.replace(/"/g, '""')}"`;
}

function renderPurgeTag(dm: JdAuditDeletedMedia): React.ReactNode {
  if (dm.purgeConfirmed) {
    return (
      <Tag
        color="success"
        icon={<CheckCircleOutlined />}
        style={{ margin: 0, fontSize: 11 }}
      >
        {dm.cloudDeleted ? '本地+云端已彻底删除' : '本地已彻底删除'}
      </Tag>
    );
  }
  return (
    <Tag
      color="warning"
      icon={<ExclamationCircleOutlined />}
      style={{ margin: 0, fontSize: 11 }}
    >
      {dm.localDeleted ? '本地已删（云端待复核）' : '物理清理未完全确认'}
    </Tag>
  );
}

/**
 * 京东图文审核与删图回传日志抽屉：
 * 展示单图删除、驳回、资产永删、整篇删稿与 SKU 剔除的物理清除回执与原因，支持按关键词检索与 CSV 导出复盘。
 */
export const JdAuditFeedbackLogDrawer: React.FC<
  JdAuditFeedbackLogDrawerProps
> = ({ open, onClose }) => {
  const { token } = theme.useToken();
  const [filterMode, setFilterMode] = useState<LogFilterMode>('deleted');
  const [kwInput, setKwInput] = useState('');
  const [appliedKw, setAppliedKw] = useState('');

  const { data, isLoading, isFetching, refetch } = useQuery({
    queryKey: ['jd-graphic-audit-feedback', filterMode, appliedKw],
    queryFn: () =>
      jdApi.listJdAuditFeedback({
        onlyDeleted: filterMode === 'deleted',
        actionType: filterMode === 'reject' ? 'reject' : undefined,
        keyword: appliedKw || undefined,
        limit: 100,
      }),
    enabled: open,
  });

  const items: JdAuditFeedback[] = useMemo(() => data?.items || [], [data]);

  const handleExportCsv = () => {
    if (items.length === 0) return;
    const header = [
      '时间',
      '类型',
      'SKU',
      '槽位',
      '审核人',
      '原因',
      '备注',
      '空镜组',
      '关联动作',
      '已删除图片/资产明细',
      '彻底清除确认',
    ];
    const rows = items.map((it) => {
      const meta = ACTION_META[it.actionType] || {
        label: it.actionType,
        color: 'default',
      };
      const deletedDesc = (it.deletedMedia || [])
        .map((dm) => {
          const scope = SCOPE_LABELS[dm.scope] || dm.scope;
          const idx = dm.panelIndex ? `第${dm.panelIndex}张 ` : '';
          const name = dm.fileName || dm.assetUid || '';
          const title = dm.assetTitle ? `(${dm.assetTitle})` : '';
          return `[${scope}] ${idx}${name}${title}`;
        })
        .join(' | ');
      const allPurged =
        (it.deletedMedia || []).length > 0 &&
        (it.deletedMedia || []).every((dm) => dm.purgeConfirmed);
      return [
        dayjs(it.createdAt).format('YYYY-MM-DD HH:mm:ss'),
        meta.label,
        it.skuId || '',
        it.slotIndex ? `#${it.slotIndex}` : '',
        it.auditorName || '',
        (it.reasons || []).join('；'),
        it.customNote || '',
        it.sceneGroupId || '',
        (it.affectedPoseUids || []).join(' / '),
        deletedDesc,
        (it.deletedMedia || []).length > 0
          ? allPurged
            ? '已彻底删除'
            : '待复核'
          : '-',
      ]
        .map(formatCsvCell)
        .join(',');
    });
    const csv = `\uFEFF${[header.map(formatCsvCell).join(','), ...rows].join('\n')}`;
    const blob = new Blob([csv], { type: 'text/csv;charset=utf-8;' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `jd-audit-delete-logs-${dayjs().format('YYYYMMDD-HHmmss')}.csv`;
    document.body.appendChild(a);
    a.click();
    document.body.removeChild(a);
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
  };

  return (
    <Drawer
      open={open}
      onClose={onClose}
      size={720}
      destroyOnHidden={false}
      title={
        <Space size={8}>
          <span>审核与删图回传日志</span>
          <Tag color="blue" style={{ margin: 0, borderRadius: 999 }}>
            共 {items.length} 条
          </Tag>
        </Space>
      }
      extra={
        <Space size={8}>
          <Button
            size="small"
            icon={<ReloadOutlined spin={isFetching} />}
            onClick={() => void refetch()}
          >
            刷新
          </Button>
          <Button
            size="small"
            icon={<DownloadOutlined />}
            disabled={items.length === 0}
            onClick={handleExportCsv}
          >
            导出 CSV
          </Button>
        </Space>
      }
    >
      <Flex vertical gap={12}>
        <Flex justify="space-between" align="center" gap={10} wrap="wrap">
          <Segmented
            size="small"
            value={filterMode}
            onChange={(val) => setFilterMode(val as LogFilterMode)}
            options={[
              { label: '仅看已删图片', value: 'deleted' },
              { label: '审核驳回', value: 'reject' },
              { label: '全部回传', value: 'all' },
            ]}
          />
          <Input
            allowClear
            size="small"
            style={{ width: 250 }}
            prefix={<SearchOutlined />}
            placeholder="搜 SKU / 动作UID / 空镜组 / 原因"
            value={kwInput}
            onChange={(e) => {
              const v = e.target.value;
              setKwInput(v);
              if (!v) setAppliedKw('');
            }}
            onPressEnter={() => setAppliedKw(kwInput.trim())}
          />
        </Flex>

        {isLoading ? (
          <Flex justify="center" style={{ padding: 48 }}>
            <Spin />
          </Flex>
        ) : items.length === 0 ? (
          <Empty
            description="暂无匹配的审核与删图回传记录"
            style={{ paddingBlock: 48 }}
          />
        ) : (
          <Flex vertical gap={10}>
            {items.map((it) => {
              const meta = ACTION_META[it.actionType] || {
                label: it.actionType,
                color: 'default',
              };
              const deletedList = it.deletedMedia || [];
              const dispositions = it.assetDispositions || [];
              return (
                <div
                  key={it.id}
                  style={{
                    padding: '12px 14px',
                    borderRadius: 10,
                    border: `1px solid ${token.colorBorderSecondary}`,
                    background: token.colorBgContainer,
                  }}
                >
                  <Flex
                    justify="space-between"
                    align="center"
                    gap={8}
                    wrap="wrap"
                    style={{ marginBottom: 6 }}
                  >
                    <Space size={6} wrap>
                      <Tag
                        color={meta.color}
                        style={{ margin: 0, fontWeight: 500 }}
                      >
                        {meta.label}
                      </Tag>
                      {it.skuId && (
                        <Text strong style={{ fontSize: 12.5 }}>
                          SKU {it.skuId}
                        </Text>
                      )}
                      {it.slotIndex > 0 && (
                        <Tag style={{ margin: 0 }}>槽位 #{it.slotIndex}</Tag>
                      )}
                      {it.contentId > 0 && (
                        <Text type="secondary" style={{ fontSize: 12 }}>
                          稿件 #{it.contentId}
                        </Text>
                      )}
                    </Space>
                    <Space size={8}>
                      {it.auditorName && (
                        <Text type="secondary" style={{ fontSize: 12 }}>
                          操作人：{it.auditorName}
                        </Text>
                      )}
                      <Text type="secondary" style={{ fontSize: 12 }}>
                        {dayjs(it.createdAt).format('MM-DD HH:mm:ss')}
                      </Text>
                    </Space>
                  </Flex>

                  {((it.reasons && it.reasons.length > 0) || it.customNote) && (
                    <div style={{ marginBottom: 6, fontSize: 12.5 }}>
                      {it.reasons?.length > 0 && (
                        <Text>{it.reasons.join('；')}</Text>
                      )}
                      {it.customNote && (
                        <Text
                          type="secondary"
                          style={{
                            marginLeft: it.reasons?.length ? 8 : 0,
                          }}
                        >
                          备注：{it.customNote}
                        </Text>
                      )}
                    </div>
                  )}

                  {(it.sceneGroupId ||
                    (it.affectedPoseUids && it.affectedPoseUids.length > 0) ||
                    dispositions.length > 0) && (
                    <Flex
                      gap={6}
                      wrap="wrap"
                      style={{ marginBottom: deletedList.length > 0 ? 8 : 0 }}
                    >
                      {it.sceneGroupId && (
                        <Tag style={{ margin: 0, fontSize: 11 }}>
                          空镜组：{it.sceneGroupId}
                        </Tag>
                      )}
                      {dispositions.map((d) => (
                        <Tag
                          key={`${it.id}-disp-${d.assetKind || 'x'}-${d.assetUid || d.sceneGroupId || d.disposition}-${d.assetId || 0}`}
                          color={
                            d.disposition === 'delete' ||
                            d.disposition === 'delete_asset'
                              ? 'red'
                              : d.disposition === 'needs_adjust'
                                ? 'orange'
                                : 'default'
                          }
                          style={{ margin: 0, fontSize: 11 }}
                        >
                          {d.assetTitle || d.assetUid || d.sceneGroupId}
                          {d.posePool ? `(${d.posePool})` : ''} ·{' '}
                          {d.disposition === 'delete' ||
                          d.disposition === 'delete_asset'
                            ? '永删资产'
                            : d.disposition === 'needs_adjust'
                              ? '移入待调整'
                              : d.disposition === 'retag'
                                ? '改3维标签'
                                : '保留'}
                        </Tag>
                      ))}
                    </Flex>
                  )}

                  {deletedList.length > 0 && (
                    <Flex
                      vertical
                      gap={4}
                      style={{
                        padding: '8px 10px',
                        borderRadius: 8,
                        background: token.colorFillQuaternary,
                      }}
                    >
                      {deletedList.map((dm) => (
                        <Flex
                          key={`${it.id}-dm-${dm.scope}-${dm.panelIndex || 0}-${dm.objectKey || dm.fileName || dm.assetUid || dm.originalUrl || 'item'}`}
                          justify="space-between"
                          align="center"
                          gap={8}
                          wrap="wrap"
                        >
                          <Space size={6} wrap>
                            <Tag style={{ margin: 0, fontSize: 11 }}>
                              {SCOPE_LABELS[dm.scope] || dm.scope}
                            </Tag>
                            <Text style={{ fontSize: 12 }}>
                              {dm.panelIndex ? `第${dm.panelIndex}张 · ` : ''}
                              {dm.shotLabel ? `${dm.shotLabel} · ` : ''}
                              {dm.fileName || dm.assetUid || '-'}
                              {dm.assetTitle &&
                              dm.assetTitle !== dm.fileName &&
                              dm.assetTitle !== dm.assetUid
                                ? ` (${dm.assetTitle})`
                                : ''}
                            </Text>
                          </Space>
                          {renderPurgeTag(dm)}
                        </Flex>
                      ))}
                    </Flex>
                  )}
                </div>
              );
            })}
          </Flex>
        )}
      </Flex>
    </Drawer>
  );
};
