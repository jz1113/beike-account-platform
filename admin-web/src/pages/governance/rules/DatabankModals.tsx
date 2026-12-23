import { DownloadOutlined, InboxOutlined } from '@ant-design/icons';
import {
  Alert,
  App,
  Button,
  Flex,
  Modal,
  Radio,
  Select,
  Space,
  Tag,
  Typography,
  Upload,
} from 'antd';
import React, { useEffect, useMemo, useState } from 'react';
import QuarkDedupScopeSelect, {
  DEFAULT_QUARK_DEDUP_SCOPES,
  formatQuarkDedupScopeLabel,
  type QuarkDedupScope,
} from '@/components/QuarkDedupScopeSelect';
import { governanceApi } from '@/services/manage/governance';
import {
  downloadPostWithAuth,
  downloadWithAuth,
  materializeUploadFile,
} from '@/services/manage/transport';
import type { GovernanceDatabankSummary } from '@/services/manage/types';
import {
  BIZ_SCOPE_META,
  type ConcreteGovernanceBiz,
  SUPPLIER_DEPT_META,
  SUPPLIER_DEPT_ORDER,
  type SupplierDeptKey,
} from '../components/GovernanceScopeBar';

const { Text } = Typography;

const DATABANK_TEMPLATE_MAP: Record<
  ConcreteGovernanceBiz,
  { historyKind: string; whitelistKind?: string }
> = {
  quark_account: {
    historyKind: 'HISTORY',
    whitelistKind: 'QUARK_CUSTOMER',
  },
  meituan_novel: {
    historyKind: 'MEITUAN_DATABANK',
  },
  jd_graphic: {
    historyKind: 'JD_GRAPHIC_DATABANK',
  },
  jd_video: {
    historyKind: 'JD_VIDEO_DATABANK',
  },
};

function useMemoDeptList(
  allowedProjects: ConcreteGovernanceBiz[],
): SupplierDeptKey[] {
  return useMemo(() => {
    const set = new Set(allowedProjects.map((p) => BIZ_SCOPE_META[p].deptKey));
    return SUPPLIER_DEPT_ORDER.filter((d) => set.has(d));
  }, [allowedProjects]);
}

interface DatabankImportModalProps {
  open: boolean;
  allowedProjects: ConcreteGovernanceBiz[];
  defaultBizLine: ConcreteGovernanceBiz;
  defaultKind: 'HISTORY' | 'WHITELIST';
  onClose: () => void;
  onImported: () => Promise<void>;
}

export const DatabankImportModal: React.FC<DatabankImportModalProps> = ({
  open,
  allowedProjects,
  defaultBizLine,
  defaultKind,
  onClose,
  onImported,
}) => {
  const { message } = App.useApp();
  const [bizLine, setBizLine] = useState<ConcreteGovernanceBiz>(defaultBizLine);
  const [kind, setKind] = useState<'HISTORY' | 'WHITELIST'>(defaultKind);
  const [file, setFile] = useState<File | null>(null);
  const [uploading, setUploading] = useState(false);

  useEffect(() => {
    if (open) {
      setBizLine(defaultBizLine);
      setKind(defaultKind);
      setFile(null);
    }
  }, [open, defaultBizLine, defaultKind]);

  const allowedDepts = useMemoDeptList(allowedProjects);
  const activeDept = BIZ_SCOPE_META[bizLine].deptKey;
  const deptProjects = SUPPLIER_DEPT_META[activeDept].projects.filter((p) =>
    allowedProjects.includes(p),
  );

  const tplMeta = DATABANK_TEMPLATE_MAP[bizLine];
  const dlKind =
    kind === 'WHITELIST' && tplMeta.whitelistKind
      ? tplMeta.whitelistKind
      : tplMeta.historyKind;

  const handleDeptChange = (nextDept: SupplierDeptKey) => {
    const firstProj = SUPPLIER_DEPT_META[nextDept].projects.find((p) =>
      allowedProjects.includes(p),
    );
    if (firstProj) setBizLine(firstProj);
  };

  const handleImport = async () => {
    if (!file) return;
    setUploading(true);
    try {
      const res = await governanceApi.importGovernanceDatabank({
        bizLine,
        databankKind: kind,
        file,
      });
      if ('keysAdded' in res && 'accepted' in res) {
        message.success(
          `底库导入完成：新增 ${res.accepted} 条，重复跳过 ${res.duplicates} 条，新增排重键 ${res.keysAdded} 个`,
        );
      } else if ('matched' in res && 'createdCount' in res) {
        message.success(
          `授权库同步完成：命中 ${res.matched} 条，待认领 ${res.createdCount} 条`,
        );
      } else {
        message.success('底库数据导入完成');
      }
      await onImported();
      onClose();
    } finally {
      setUploading(false);
    }
  };

  return (
    <Modal
      open={open}
      centered
      destroyOnHidden
      width={660}
      title="导入数据底库（历史排重 / 官方授权沉淀）"
      onCancel={onClose}
      footer={[
        <Button key="cancel" onClick={onClose}>
          取消
        </Button>,
        <Button
          key="submit"
          type="primary"
          disabled={!file}
          loading={uploading}
          onClick={() => void handleImport()}
        >
          确认导入底库
        </Button>,
      ]}
    >
      <Flex vertical gap={14} style={{ paddingTop: 4 }}>
        <Flex gap={10} wrap align="center">
          {allowedDepts.length > 1 && (
            <div>
              <Text
                type="secondary"
                style={{ fontSize: 12, display: 'block', marginBottom: 4 }}
              >
                所属平台业务
              </Text>
              <Select
                style={{ width: 142 }}
                value={activeDept}
                onChange={(v) => handleDeptChange(v as SupplierDeptKey)}
                options={allowedDepts.map((dk) => {
                  const dm = SUPPLIER_DEPT_META[dk];
                  return {
                    value: dk,
                    label: (
                      <Space size={6} align="center">
                        {dm.icon}
                        <span>{dm.label}</span>
                      </Space>
                    ),
                  };
                })}
              />
            </div>
          )}

          <div>
            <Text
              type="secondary"
              style={{ fontSize: 12, display: 'block', marginBottom: 4 }}
            >
              归属子项目
            </Text>
            <Select
              style={{ width: 148 }}
              value={bizLine}
              onChange={(v) => setBizLine(v)}
              options={deptProjects.map((pk) => {
                const pm = BIZ_SCOPE_META[pk];
                return {
                  value: pk,
                  label: (
                    <Space size={6} align="center">
                      {pm.icon}
                      <span>{pm.shortLabel}</span>
                    </Space>
                  ),
                };
              })}
            />
          </div>

          <div>
            <Text
              type="secondary"
              style={{ fontSize: 12, display: 'block', marginBottom: 4 }}
            >
              底库类型
            </Text>
            <Radio.Group
              value={kind}
              onChange={(e) => setKind(e.target.value)}
              optionType="button"
              options={[
                {
                  label:
                    bizLine === 'quark_account'
                      ? '历史查重底库'
                      : bizLine === 'meituan_novel'
                        ? '历史版权查重库'
                        : '历史SKU与稿件库',
                  value: 'HISTORY',
                },
                {
                  label:
                    bizLine === 'quark_account'
                      ? '官方客户授权库'
                      : '官方授权/白名单库',
                  value: 'WHITELIST',
                },
              ]}
            />
          </div>
        </Flex>

        <Flex justify="space-between" align="center">
          <Text type="secondary" style={{ fontSize: 12 }}>
            {bizLine === 'quark_account'
              ? kind === 'WHITELIST'
                ? '支持上传 12 列官方客户授权表（.xlsx / .csv），自动按最新操作时间去重合并。'
                : '支持上传夸克历史查重表（.xlsx），系统自动提取平台/账号ID/主页规范链接锁入查重键。'
              : bizLine === 'meituan_novel'
                ? '按外部书号、书名+作者、源站链接自动生成排重主键，新建书籍时即时校验拦截。'
                : '按京东 SKU、标题、线上内容ID 生成排重主键，新建与批量导入供稿时自动排重。'}
          </Text>
          <Button
            size="small"
            icon={<DownloadOutlined />}
            onClick={() =>
              void downloadWithAuth(
                `/api/governance/templates/${encodeURIComponent(bizLine)}/${encodeURIComponent(dlKind)}/download`,
                `${bizLine}-${dlKind}.xlsx`,
              )
            }
          >
            下载模板
          </Button>
        </Flex>

        <Upload.Dragger
          accept={
            bizLine === 'quark_account' && kind === 'HISTORY'
              ? '.xlsx'
              : '.xlsx,.csv'
          }
          maxCount={1}
          fileList={file ? [{ uid: '1', name: file.name, status: 'done' }] : []}
          onChange={(info) => {
            if (info.fileList.length === 0) setFile(null);
          }}
          beforeUpload={async (f) => {
            try {
              const memFile = await materializeUploadFile(f);
              setFile(memFile);
              return false;
            } catch {
              return Upload.LIST_IGNORE;
            }
          }}
        >
          <p className="ant-upload-drag-icon">
            <InboxOutlined />
          </p>
          <p className="ant-upload-text">
            点击或拖拽底库表格文件到此区域准备导入
          </p>
          <p className="ant-upload-hint">
            自动识别标准表头及历史发布版本表头映射，重复项自动过滤不覆盖已有记录
          </p>
        </Upload.Dragger>
      </Flex>
    </Modal>
  );
};

interface DatabankDedupModalProps {
  open: boolean;
  allowedProjects: ConcreteGovernanceBiz[];
  defaultBizLine: ConcreteGovernanceBiz;
  summary?: GovernanceDatabankSummary;
  onClose: () => void;
}

export const DatabankDedupModal: React.FC<DatabankDedupModalProps> = ({
  open,
  allowedProjects,
  defaultBizLine,
  summary,
  onClose,
}) => {
  const { message } = App.useApp();
  const [bizLine, setBizLine] = useState<ConcreteGovernanceBiz>(defaultBizLine);
  const [file, setFile] = useState<File | null>(null);
  const [busy, setBusy] = useState(false);
  const [dedupScopes, setDedupScopes] = useState<QuarkDedupScope[]>([
    ...DEFAULT_QUARK_DEDUP_SCOPES,
  ]);

  useEffect(() => {
    if (open) {
      setBizLine(defaultBizLine);
      setFile(null);
      setDedupScopes([...DEFAULT_QUARK_DEDUP_SCOPES]);
    }
  }, [open, defaultBizLine]);

  const allowedDepts = useMemoDeptList(allowedProjects);
  const activeDept = BIZ_SCOPE_META[bizLine].deptKey;
  const deptProjects = SUPPLIER_DEPT_META[activeDept].projects.filter((p) =>
    allowedProjects.includes(p),
  );
  const stat = summary?.byBiz.find((b) => b.bizLine === bizLine);

  const handleDeptChange = (nextDept: SupplierDeptKey) => {
    const firstProj = SUPPLIER_DEPT_META[nextDept].projects.find((p) =>
      allowedProjects.includes(p),
    );
    if (firstProj) setBizLine(firstProj);
  };

  const handleCheck = async () => {
    if (!file) return;
    if (bizLine === 'quark_account' && dedupScopes.length === 0) {
      message.warning('请至少选择一个比对数据库');
      return;
    }
    setBusy(true);
    try {
      const fd = new FormData();
      fd.append('file', file);
      if (bizLine === 'quark_account') {
        fd.append(
          'scopes',
          dedupScopes.length >= 4 ? 'all' : dedupScopes.join(','),
        );
      }
      const outName = `${file.name.replace(/\.(xlsx|csv)$/i, '')}（查重结果）.xlsx`;
      await downloadPostWithAuth(
        `/api/governance/databank/${encodeURIComponent(bizLine)}/dedup-check`,
        fd,
        outName,
      );
      message.success('只读批量查重完成，已开始下载结果工作簿');
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      open={open}
      centered
      destroyOnHidden
      width={620}
      title={
        bizLine === 'quark_account'
          ? `只读批量查重工具（${formatQuarkDedupScopeLabel(dedupScopes)} · 不入库）`
          : '只读批量查重工具（全库比对 · 不入库）'
      }
      onCancel={onClose}
      footer={[
        <Button key="close" onClick={onClose}>
          关闭
        </Button>,
        <Button
          key="run"
          type="primary"
          disabled={!file || (bizLine === 'quark_account' && dedupScopes.length === 0)}
          loading={busy}
          onClick={() => void handleCheck()}
        >
          执行只读查重并下载结果
        </Button>,
      ]}
    >
      <Flex vertical gap={14} style={{ paddingTop: 4 }}>
        <Flex justify="space-between" align="center" wrap gap={8}>
          <Space size={8} wrap>
            {allowedDepts.length > 1 && (
              <Select
                style={{ width: 136 }}
                value={activeDept}
                onChange={(v) => handleDeptChange(v as SupplierDeptKey)}
                options={allowedDepts.map((dk) => {
                  const dm = SUPPLIER_DEPT_META[dk];
                  return {
                    value: dk,
                    label: (
                      <Space size={6} align="center">
                        {dm.icon}
                        <span>{dm.label}</span>
                      </Space>
                    ),
                  };
                })}
              />
            )}
            <Select
              style={{ width: 142 }}
              value={bizLine}
              onChange={setBizLine}
              options={deptProjects.map((pk) => {
                const pm = BIZ_SCOPE_META[pk];
                return {
                  value: pk,
                  label: (
                    <Space size={6} align="center">
                      {pm.icon}
                      <span>{pm.shortLabel}</span>
                    </Space>
                  ),
                };
              })}
            />
          </Space>
          {stat && (
            <Space size={6} wrap>
              <Tag color="blue" style={{ margin: 0 }}>
                历史库 {stat.historyCount.toLocaleString()} 条
              </Tag>
              <Tag color="purple" style={{ margin: 0 }}>
                授权库 {stat.whitelistCount.toLocaleString()} 条
              </Tag>
              <Tag color="geekblue" style={{ margin: 0 }}>
                排重键 {stat.dedupKeyCount.toLocaleString()} 个
              </Tag>
            </Space>
          )}
        </Flex>

        <Alert
          type="info"
          showIcon
          title={
            bizLine === 'quark_account'
              ? `支持 .xlsx / .csv（含「主页链接 / 主页url」或「账号ID」列），当前将比对：${formatQuarkDedupScopeLabel(dedupScopes)}，并在原表右侧追加「查重结果、查重说明、命中机构（供应商）、命中提报人」立即下载，全程只读不入库。`
              : bizLine === 'meituan_novel'
                ? '自动比对表格中的「书号 / 书名 / 作者名 / 源站链接」，同步校验历史底库与当前在库书目，完全只读不入库。'
                : '自动比对表格中的「京东SKU编号 / 标题 / 线上内容ID」，同步校验历史底库与在库稿件表，完全只读不入库。'
          }
        />

        {bizLine === 'quark_account' && (
          <QuarkDedupScopeSelect
            value={dedupScopes}
            onChange={setDedupScopes}
          />
        )}

        <Upload.Dragger
          accept=".xlsx,.csv"
          maxCount={1}
          fileList={file ? [{ uid: '1', name: file.name, status: 'done' }] : []}
          onChange={(info) => {
            if (info.fileList.length === 0) setFile(null);
          }}
          beforeUpload={async (f) => {
            try {
              const memFile = await materializeUploadFile(f);
              setFile(memFile);
              return false;
            } catch {
              return Upload.LIST_IGNORE;
            }
          }}
        >
          <p className="ant-upload-drag-icon">
            <InboxOutlined />
          </p>
          <p className="ant-upload-text">
            将待查重工作簿拖至此处，或点击选择文件
          </p>
          <p className="ant-upload-hint">
            只读比对不写入任何底库记录，查重结论与命中详情自动追加至表格右侧
          </p>
        </Upload.Dragger>
      </Flex>
    </Modal>
  );
};
