import { SaveOutlined } from '@ant-design/icons';
import {
  App,
  Button,
  Col,
  Drawer,
  Flex,
  Input,
  InputNumber,
  Row,
  Space,
  Switch,
  Tag,
  Typography,
} from 'antd';
import dayjs from 'dayjs';
import React, { useEffect, useMemo, useState } from 'react';
import { governanceApi } from '@/services/manage/governance';
import { quarkApi } from '@/services/manage/quark';
import type {
  BizRuleConfig,
  GovernanceBizLine,
  GovernanceRuleProjectSummary,
  QuarkAdmissionSettings,
} from '@/services/manage/types';
import {
  BIZ_SCOPE_META,
  type ConcreteGovernanceBiz,
} from '../components/GovernanceScopeBar';

const { Text } = Typography;
const { TextArea } = Input;

interface RuleConfigDrawerProps {
  open: boolean;
  project: GovernanceRuleProjectSummary | null;
  onClose: () => void;
  onSaved: () => Promise<void>;
}

const DEFAULT_QUARK_SETTINGS: QuarkAdmissionSettings = {
  minFollowersBilibili: 0,
  minFollowersDouyin: 0,
  minFollowersXiaohongshu: 0,
  minWorks: 50,
};

const createEmptyBizRule = (bizLine: string): BizRuleConfig => ({
  bizLine,
  minChapterWords: 0,
  minPublishChapters: 0,
  requireCoverOnPublish: false,
  minImageCount: 0,
  minBodyWords: 0,
  minDurationSec: 0,
  maxDurationSec: 0,
  requireSkuId: false,
  enableDatabankDedup: true,
  forbiddenWords: '',
  updatedBy: '',
  updatedAt: 0,
});

export const RuleConfigDrawer: React.FC<RuleConfigDrawerProps> = ({
  open,
  project,
  onClose,
  onSaved,
}) => {
  const { message } = App.useApp();
  const [saving, setSaving] = useState(false);
  const [quarkForm, setQuarkForm] = useState<QuarkAdmissionSettings>(
    DEFAULT_QUARK_SETTINGS,
  );
  const [bizForm, setBizForm] = useState<BizRuleConfig>(
    createEmptyBizRule('meituan_novel'),
  );

  const bizLine = (project?.bizLine ||
    'quark_account') as ConcreteGovernanceBiz;
  const meta = BIZ_SCOPE_META[bizLine] || BIZ_SCOPE_META.quark_account;

  useEffect(() => {
    if (!open || !project) return;
    if (project.bizLine === 'quark_account') {
      setQuarkForm(project.quarkSettings || DEFAULT_QUARK_SETTINGS);
    } else {
      setBizForm(project.bizRule || createEmptyBizRule(project.bizLine));
    }
  }, [open, project]);

  const parsedForbiddenWords = useMemo(() => {
    return (bizForm.forbiddenWords || '')
      .split(/[,，\n\r；;]+/)
      .map((w) => w.trim())
      .filter(Boolean);
  }, [bizForm.forbiddenWords]);

  const handleSave = async () => {
    if (!project) return;
    setSaving(true);
    try {
      if (project.bizLine === 'quark_account') {
        await quarkApi.saveQuarkSettings(quarkForm);
        message.success('夸克账号准入阈值规则已保存并即时生效');
      } else {
        await governanceApi.saveBizRules(
          project.bizLine as GovernanceBizLine,
          bizForm,
        );
        message.success('业务准入、排重与违禁词规则已保存并即时生效');
      }
      await onSaved();
      onClose();
    } finally {
      setSaving(false);
    }
  };

  const fieldCardStyle: React.CSSProperties = {
    padding: '10px 12px',
    borderRadius: 10,
    background: 'var(--ant-color-fill-tertiary)',
    border: '1px solid var(--ant-color-border-secondary)',
  };

  return (
    <Drawer
      size={620}
      destroyOnHidden
      open={open}
      onClose={onClose}
      title={
        project ? (
          <Space size={8} align="center">
            {meta.icon}
            <span>配置业务准入规则：{meta.label}</span>
          </Space>
        ) : (
          '配置业务准入规则'
        )
      }
      extra={
        <Space size={8}>
          <Button onClick={onClose}>取消</Button>
          <Button
            type="primary"
            icon={<SaveOutlined />}
            loading={saving}
            onClick={() => void handleSave()}
          >
            保存并生效
          </Button>
        </Space>
      }
    >
      {project && (
        <Flex vertical gap={14}>
          {project.updatedAt > 0 && (
            <Text type="secondary" style={{ fontSize: 12 }}>
              最近更新：{project.updatedBy || '管理员'} ·{' '}
              {dayjs(project.updatedAt).format('YYYY-MM-DD HH:mm')}
            </Text>
          )}

          {project.bizLine === 'quark_account' ? (
            <>
              <div
                style={{
                  padding: '10px 12px',
                  borderRadius: 8,
                  background: 'var(--ant-color-primary-bg)',
                  border: '1px solid var(--ant-color-primary-border)',
                  fontSize: 12.5,
                  color: 'var(--ant-blue-8)',
                }}
              >
                数值设为 0
                表示不限制；保存后将在供应商「账号提报」单条录入或批量上传时即时拦截。同时系统默认开启全库三级键（主页
                URL / 平台+账号ID）强排重。
              </div>

              <Row gutter={[12, 12]}>
                {[
                  {
                    key: 'minFollowersBilibili' as const,
                    label: '哔哩哔哩最低粉丝量',
                    unit: '粉',
                  },
                  {
                    key: 'minFollowersDouyin' as const,
                    label: '抖音最低粉丝量',
                    unit: '粉',
                  },
                  {
                    key: 'minFollowersXiaohongshu' as const,
                    label: '小红书最低粉丝量',
                    unit: '粉',
                  },
                  {
                    key: 'minWorks' as const,
                    label: '最低有效作品数',
                    unit: '个',
                  },
                ].map((item) => {
                  const val = quarkForm[item.key] ?? 0;
                  return (
                    <Col span={12} key={item.key}>
                      <div style={fieldCardStyle}>
                        <Flex
                          justify="space-between"
                          align="center"
                          style={{ marginBottom: 6 }}
                        >
                          <Text style={{ fontSize: 12.5, fontWeight: 600 }}>
                            {item.label}
                          </Text>
                          <Tag
                            color={val > 0 ? 'blue' : 'default'}
                            style={{ margin: 0, fontSize: 11 }}
                          >
                            {val > 0
                              ? `≥ ${val.toLocaleString()} ${item.unit}`
                              : '不限制'}
                          </Tag>
                        </Flex>
                        <InputNumber
                          style={{ width: '100%' }}
                          min={0}
                          precision={0}
                          value={val}
                          onChange={(v) =>
                            setQuarkForm((p) => ({
                              ...p,
                              [item.key]: Number(v || 0),
                            }))
                          }
                        />
                      </div>
                    </Col>
                  );
                })}
              </Row>
            </>
          ) : (
            <>
              <div
                style={{
                  padding: '10px 12px',
                  borderRadius: 8,
                  background: 'var(--ant-color-primary-bg)',
                  border: '1px solid var(--ant-color-primary-border)',
                  fontSize: 12.5,
                  color: 'var(--ant-blue-8)',
                }}
              >
                数值设为 0 表示不限制；保存后在新建、编辑、Excel
                批量导入及上架发布环节即时生效拦截。
              </div>

              <Row gutter={[12, 12]}>
                {project.bizLine === 'meituan_novel' && (
                  <>
                    <Col span={12}>
                      <div style={fieldCardStyle}>
                        <Flex
                          justify="space-between"
                          align="center"
                          style={{ marginBottom: 6 }}
                        >
                          <Text style={{ fontSize: 12.5, fontWeight: 600 }}>
                            单章最低字数（字）
                          </Text>
                          <Tag
                            color={
                              bizForm.minChapterWords > 0 ? 'blue' : 'default'
                            }
                            style={{ margin: 0, fontSize: 11 }}
                          >
                            {bizForm.minChapterWords > 0
                              ? `≥ ${bizForm.minChapterWords.toLocaleString()} 字`
                              : '不限制'}
                          </Tag>
                        </Flex>
                        <InputNumber
                          style={{ width: '100%' }}
                          min={0}
                          precision={0}
                          value={bizForm.minChapterWords}
                          onChange={(v) =>
                            setBizForm((p) => ({
                              ...p,
                              minChapterWords: Number(v || 0),
                            }))
                          }
                        />
                      </div>
                    </Col>
                    <Col span={12}>
                      <div style={fieldCardStyle}>
                        <Flex
                          justify="space-between"
                          align="center"
                          style={{ marginBottom: 6 }}
                        >
                          <Text style={{ fontSize: 12.5, fontWeight: 600 }}>
                            上架最低章节数（章）
                          </Text>
                          <Tag
                            color={
                              bizForm.minPublishChapters > 0
                                ? 'blue'
                                : 'default'
                            }
                            style={{ margin: 0, fontSize: 11 }}
                          >
                            {bizForm.minPublishChapters > 0
                              ? `≥ ${bizForm.minPublishChapters} 章`
                              : '不限制'}
                          </Tag>
                        </Flex>
                        <InputNumber
                          style={{ width: '100%' }}
                          min={0}
                          precision={0}
                          value={bizForm.minPublishChapters}
                          onChange={(v) =>
                            setBizForm((p) => ({
                              ...p,
                              minPublishChapters: Number(v || 0),
                            }))
                          }
                        />
                      </div>
                    </Col>
                    <Col span={12}>
                      <div style={fieldCardStyle}>
                        <Flex
                          justify="space-between"
                          align="center"
                          style={{ marginBottom: 8 }}
                        >
                          <Text style={{ fontSize: 12.5, fontWeight: 600 }}>
                            上架前强制校验封面图
                          </Text>
                          <Tag
                            color={
                              bizForm.requireCoverOnPublish ? 'blue' : 'default'
                            }
                            style={{ margin: 0, fontSize: 11 }}
                          >
                            {bizForm.requireCoverOnPublish
                              ? '强制校验'
                              : '不限制'}
                          </Tag>
                        </Flex>
                        <Switch
                          checked={bizForm.requireCoverOnPublish}
                          checkedChildren="开启校验"
                          unCheckedChildren="不限制"
                          onChange={(checked) =>
                            setBizForm((p) => ({
                              ...p,
                              requireCoverOnPublish: checked,
                            }))
                          }
                        />
                      </div>
                    </Col>
                  </>
                )}

                {project.bizLine === 'jd_graphic' && (
                  <>
                    <Col span={12}>
                      <div style={fieldCardStyle}>
                        <Flex
                          justify="space-between"
                          align="center"
                          style={{ marginBottom: 6 }}
                        >
                          <Text style={{ fontSize: 12.5, fontWeight: 600 }}>
                            最少实拍图张数（张）
                          </Text>
                          <Tag
                            color={
                              bizForm.minImageCount > 0 ? 'blue' : 'default'
                            }
                            style={{ margin: 0, fontSize: 11 }}
                          >
                            {bizForm.minImageCount > 0
                              ? `≥ ${bizForm.minImageCount} 张`
                              : '不限制'}
                          </Tag>
                        </Flex>
                        <InputNumber
                          style={{ width: '100%' }}
                          min={0}
                          precision={0}
                          value={bizForm.minImageCount}
                          onChange={(v) =>
                            setBizForm((p) => ({
                              ...p,
                              minImageCount: Number(v || 0),
                            }))
                          }
                        />
                      </div>
                    </Col>
                    <Col span={12}>
                      <div style={fieldCardStyle}>
                        <Flex
                          justify="space-between"
                          align="center"
                          style={{ marginBottom: 6 }}
                        >
                          <Text style={{ fontSize: 12.5, fontWeight: 600 }}>
                            种草正文最低字数（字）
                          </Text>
                          <Tag
                            color={
                              bizForm.minBodyWords > 0 ? 'blue' : 'default'
                            }
                            style={{ margin: 0, fontSize: 11 }}
                          >
                            {bizForm.minBodyWords > 0
                              ? `≥ ${bizForm.minBodyWords.toLocaleString()} 字`
                              : '不限制'}
                          </Tag>
                        </Flex>
                        <InputNumber
                          style={{ width: '100%' }}
                          min={0}
                          precision={0}
                          value={bizForm.minBodyWords}
                          onChange={(v) =>
                            setBizForm((p) => ({
                              ...p,
                              minBodyWords: Number(v || 0),
                            }))
                          }
                        />
                      </div>
                    </Col>
                    <Col span={12}>
                      <div style={fieldCardStyle}>
                        <Flex
                          justify="space-between"
                          align="center"
                          style={{ marginBottom: 8 }}
                        >
                          <Text style={{ fontSize: 12.5, fontWeight: 600 }}>
                            强制绑定京东商品 SKU
                          </Text>
                          <Tag
                            color={bizForm.requireSkuId ? 'blue' : 'default'}
                            style={{ margin: 0, fontSize: 11 }}
                          >
                            {bizForm.requireSkuId ? '必填 SKU' : '选填'}
                          </Tag>
                        </Flex>
                        <Switch
                          checked={bizForm.requireSkuId}
                          checkedChildren="必填 SKU"
                          unCheckedChildren="选填"
                          onChange={(checked) =>
                            setBizForm((p) => ({ ...p, requireSkuId: checked }))
                          }
                        />
                      </div>
                    </Col>
                  </>
                )}

                {project.bizLine === 'jd_video' && (
                  <>
                    <Col span={12}>
                      <div style={fieldCardStyle}>
                        <Flex
                          justify="space-between"
                          align="center"
                          style={{ marginBottom: 6 }}
                        >
                          <Text style={{ fontSize: 12.5, fontWeight: 600 }}>
                            短视频最短时长（秒）
                          </Text>
                          <Tag
                            color={
                              bizForm.minDurationSec > 0 ? 'blue' : 'default'
                            }
                            style={{ margin: 0, fontSize: 11 }}
                          >
                            {bizForm.minDurationSec > 0
                              ? `≥ ${bizForm.minDurationSec} 秒`
                              : '不限制'}
                          </Tag>
                        </Flex>
                        <InputNumber
                          style={{ width: '100%' }}
                          min={0}
                          precision={0}
                          value={bizForm.minDurationSec}
                          onChange={(v) =>
                            setBizForm((p) => ({
                              ...p,
                              minDurationSec: Number(v || 0),
                            }))
                          }
                        />
                      </div>
                    </Col>
                    <Col span={12}>
                      <div style={fieldCardStyle}>
                        <Flex
                          justify="space-between"
                          align="center"
                          style={{ marginBottom: 6 }}
                        >
                          <Text style={{ fontSize: 12.5, fontWeight: 600 }}>
                            短视频最长时长（秒）
                          </Text>
                          <Tag
                            color={
                              bizForm.maxDurationSec > 0 ? 'blue' : 'default'
                            }
                            style={{ margin: 0, fontSize: 11 }}
                          >
                            {bizForm.maxDurationSec > 0
                              ? `≤ ${bizForm.maxDurationSec} 秒`
                              : '不限制'}
                          </Tag>
                        </Flex>
                        <InputNumber
                          style={{ width: '100%' }}
                          min={0}
                          precision={0}
                          value={bizForm.maxDurationSec}
                          onChange={(v) =>
                            setBizForm((p) => ({
                              ...p,
                              maxDurationSec: Number(v || 0),
                            }))
                          }
                        />
                      </div>
                    </Col>
                    <Col span={12}>
                      <div style={fieldCardStyle}>
                        <Flex
                          justify="space-between"
                          align="center"
                          style={{ marginBottom: 8 }}
                        >
                          <Text style={{ fontSize: 12.5, fontWeight: 600 }}>
                            强制绑定京东商品 SKU
                          </Text>
                          <Tag
                            color={bizForm.requireSkuId ? 'blue' : 'default'}
                            style={{ margin: 0, fontSize: 11 }}
                          >
                            {bizForm.requireSkuId ? '必填 SKU' : '选填'}
                          </Tag>
                        </Flex>
                        <Switch
                          checked={bizForm.requireSkuId}
                          checkedChildren="必填 SKU"
                          unCheckedChildren="选填"
                          onChange={(checked) =>
                            setBizForm((p) => ({ ...p, requireSkuId: checked }))
                          }
                        />
                      </div>
                    </Col>
                  </>
                )}

                <Col span={12}>
                  <div style={fieldCardStyle}>
                    <Flex
                      justify="space-between"
                      align="center"
                      style={{ marginBottom: 8 }}
                    >
                      <Text style={{ fontSize: 12.5, fontWeight: 600 }}>
                        数据底库自动排重拦截
                      </Text>
                      <Tag
                        color={
                          bizForm.enableDatabankDedup ? 'green' : 'default'
                        }
                        style={{ margin: 0, fontSize: 11 }}
                      >
                        {bizForm.enableDatabankDedup ? '已开启拦截' : '已关闭'}
                      </Tag>
                    </Flex>
                    <Switch
                      checked={bizForm.enableDatabankDedup}
                      checkedChildren="强排重开启"
                      unCheckedChildren="不校验"
                      onChange={(checked) =>
                        setBizForm((p) => ({
                          ...p,
                          enableDatabankDedup: checked,
                        }))
                      }
                    />
                  </div>
                </Col>
              </Row>

              <div style={fieldCardStyle}>
                <Flex
                  justify="space-between"
                  align="center"
                  wrap
                  gap={8}
                  style={{ marginBottom: 8 }}
                >
                  <Text style={{ fontSize: 12.5, fontWeight: 600 }}>
                    业务违禁词拦截词库（逗号、分号或换行分隔）
                  </Text>
                  <Tag
                    color={
                      parsedForbiddenWords.length > 0 ? 'orange' : 'default'
                    }
                    style={{ margin: 0 }}
                  >
                    已解析 {parsedForbiddenWords.length} 个词条
                  </Tag>
                </Flex>
                <TextArea
                  rows={4}
                  placeholder="输入需要拦截的违禁词、极限词或敏感词，保存后即时生效..."
                  value={bizForm.forbiddenWords}
                  onChange={(e) =>
                    setBizForm((p) => ({
                      ...p,
                      forbiddenWords: e.target.value,
                    }))
                  }
                />
                {parsedForbiddenWords.length > 0 && (
                  <Space size={[4, 4]} wrap style={{ marginTop: 8 }}>
                    {parsedForbiddenWords.slice(0, 12).map((w) => (
                      <Tag key={w} color="warning" style={{ margin: 0 }}>
                        {w}
                      </Tag>
                    ))}
                    {parsedForbiddenWords.length > 12 && (
                      <Text type="secondary" style={{ fontSize: 12 }}>
                        +{parsedForbiddenWords.length - 12} 个
                      </Text>
                    )}
                  </Space>
                )}
              </div>
            </>
          )}
        </Flex>
      )}
    </Drawer>
  );
};
