import { ReloadOutlined, SaveOutlined } from '@ant-design/icons';
import {
  App,
  Button,
  Card,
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
  maxImageCount: 0,
  minTitleWords: 0,
  maxTitleWords: 0,
  minBodyWords: 0,
  maxBodyWords: 0,
  maxPostsPerSku: 0,
  forbidTitleSpaceBreak: false,
  requireBodyPunctuation: false,
  enableCrossWordScan: false,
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

  const [forbiddenKeyword, setForbiddenKeyword] = useState('');

  const bizLine = (project?.bizLine ||
    'quark_account') as ConcreteGovernanceBiz;
  const meta = BIZ_SCOPE_META[bizLine] || BIZ_SCOPE_META.quark_account;

  useEffect(() => {
    if (!open || !project) return;
    setForbiddenKeyword('');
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

  const matchedForbiddenWords = useMemo(() => {
    const q = forbiddenKeyword.trim().toLowerCase();
    if (!q) return parsedForbiddenWords;
    return parsedForbiddenWords.filter((w) => w.toLowerCase().includes(q));
  }, [parsedForbiddenWords, forbiddenKeyword]);

  const formatRangeLabel = (
    minVal?: number,
    maxVal?: number,
    unit = '字',
  ): { text: string; invalid: boolean; active: boolean } => {
    const min = Number(minVal || 0);
    const max = Number(maxVal || 0);
    if (max > 0 && min > max) {
      return {
        text: `区间异常：下限 ${min} > 上限 ${max}`,
        invalid: true,
        active: true,
      };
    }
    if (min > 0 && max > 0) {
      return {
        text: `生效区间：${min} ~ ${max} ${unit}`,
        invalid: false,
        active: true,
      };
    }
    if (min > 0) {
      return {
        text: `生效阈值：≥ ${min} ${unit}`,
        invalid: false,
        active: true,
      };
    }
    if (max > 0) {
      return {
        text: `生效阈值：≤ ${max} ${unit}`,
        invalid: false,
        active: true,
      };
    }
    return { text: '不限制', invalid: false, active: false };
  };

  const applyJdGraphicSopPreset = () => {
    setBizForm((p) => ({
      ...p,
      minImageCount: 3,
      maxImageCount: 20,
      minTitleWords: 12,
      maxTitleWords: 20,
      minBodyWords: 80,
      maxBodyWords: 250,
      maxPostsPerSku: 5,
      forbidTitleSpaceBreak: true,
      requireBodyPunctuation: true,
      enableCrossWordScan: true,
      requireSkuId: true,
      enableDatabankDedup: true,
    }));
    message.success(
      '已按《京东商品种草图文 SOP》填充标准阈值（保留现有违禁词库），请点击右上角「保存并生效」',
    );
  };

  const handleSave = async () => {
    if (!project) return;
    if (project.bizLine === 'jd_graphic') {
      if (
        (bizForm.maxTitleWords || 0) > 0 &&
        (bizForm.minTitleWords || 0) > (bizForm.maxTitleWords || 0)
      ) {
        message.error('标题最少字数不能大于标题最多字数');
        return;
      }
      if (
        (bizForm.maxBodyWords || 0) > 0 &&
        (bizForm.minBodyWords || 0) > (bizForm.maxBodyWords || 0)
      ) {
        message.error('正文最低字数不能大于正文最高字数');
        return;
      }
      if (
        (bizForm.maxImageCount || 0) > 0 &&
        (bizForm.minImageCount || 0) > (bizForm.maxImageCount || 0)
      ) {
        message.error('最少实拍图张数不能大于最多实拍图张数');
        return;
      }
    }
    if (
      project.bizLine === 'jd_video' &&
      (bizForm.maxDurationSec || 0) > 0 &&
      (bizForm.minDurationSec || 0) > (bizForm.maxDurationSec || 0)
    ) {
      message.error('最短视频时长不能大于最长视频时长');
      return;
    }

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
      size={680}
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

                {project.bizLine === 'jd_graphic' &&
                  (() => {
                    const titleRange = formatRangeLabel(
                      bizForm.minTitleWords,
                      bizForm.maxTitleWords,
                      '字',
                    );
                    const bodyRange = formatRangeLabel(
                      bizForm.minBodyWords,
                      bizForm.maxBodyWords,
                      '字',
                    );
                    const imgRange = formatRangeLabel(
                      bizForm.minImageCount,
                      bizForm.maxImageCount,
                      '张',
                    );
                    const renderNumField = (
                      fieldKey:
                        | 'minTitleWords'
                        | 'maxTitleWords'
                        | 'minBodyWords'
                        | 'maxBodyWords'
                        | 'minImageCount'
                        | 'maxImageCount'
                        | 'maxPostsPerSku',
                      label: string,
                      unit: string,
                      prefix: '≥' | '≤',
                      hint: string,
                    ) => {
                      const val = Number(bizForm[fieldKey] || 0);
                      return (
                        <Col span={12} key={fieldKey}>
                          <div style={fieldCardStyle}>
                            <Flex
                              justify="space-between"
                              align="center"
                              style={{ marginBottom: 4 }}
                            >
                              <Text style={{ fontSize: 12.5, fontWeight: 600 }}>
                                {label}
                              </Text>
                              <Tag
                                color={val > 0 ? 'blue' : 'default'}
                                style={{ margin: 0, fontSize: 11 }}
                              >
                                {val > 0
                                  ? `${prefix} ${val.toLocaleString()} ${unit}`
                                  : '不限制'}
                              </Tag>
                            </Flex>
                            <Text
                              type="secondary"
                              style={{
                                display: 'block',
                                fontSize: 11.5,
                                marginBottom: 6,
                              }}
                            >
                              {hint}
                            </Text>
                            <InputNumber
                              style={{ width: '100%' }}
                              min={0}
                              precision={0}
                              value={val}
                              onChange={(v) =>
                                setBizForm((p) => ({
                                  ...p,
                                  [fieldKey]: Number(v || 0),
                                }))
                              }
                            />
                          </div>
                        </Col>
                      );
                    };
                    const renderSwitchField = (
                      swKey:
                        | 'forbidTitleSpaceBreak'
                        | 'requireBodyPunctuation'
                        | 'requireSkuId'
                        | 'enableCrossWordScan',
                      label: string,
                      onText: string,
                      offText: string,
                      hint: string,
                    ) => {
                      const checked = Boolean(bizForm[swKey]);
                      return (
                        <Col span={12} key={swKey}>
                          <div style={fieldCardStyle}>
                            <Flex
                              justify="space-between"
                              align="center"
                              style={{ marginBottom: 4 }}
                            >
                              <Text style={{ fontSize: 12.5, fontWeight: 600 }}>
                                {label}
                              </Text>
                              <Tag
                                color={checked ? 'blue' : 'default'}
                                style={{ margin: 0, fontSize: 11 }}
                              >
                                {checked ? onText : offText}
                              </Tag>
                            </Flex>
                            <Text
                              type="secondary"
                              style={{
                                display: 'block',
                                fontSize: 11.5,
                                marginBottom: 8,
                              }}
                            >
                              {hint}
                            </Text>
                            <Switch
                              checked={checked}
                              checkedChildren={onText}
                              unCheckedChildren={offText}
                              onChange={(val) =>
                                setBizForm((p) => ({ ...p, [swKey]: val }))
                              }
                            />
                          </div>
                        </Col>
                      );
                    };
                    return (
                      <Col span={24}>
                        <Flex vertical gap={12}>
                          <Card
                            size="small"
                            variant="outlined"
                            style={{
                              borderRadius: 10,
                              background: 'rgba(248, 250, 252, 0.9)',
                            }}
                            styles={{ body: { padding: '10px 12px' } }}
                          >
                            <Flex
                              justify="space-between"
                              align="center"
                              wrap
                              gap={8}
                            >
                              <div style={{ flex: 1, minWidth: 260 }}>
                                <Text
                                  style={{ fontSize: 12.5, fontWeight: 600 }}
                                >
                                  SOP 标准基准对照（中英混排每 2 英文/数字折算 1
                                  字）
                                </Text>
                                <div
                                  style={{
                                    fontSize: 11.5,
                                    color: 'var(--ant-color-text-secondary)',
                                    marginTop: 2,
                                  }}
                                >
                                  标题 12~20 字（甜区 13~18 字） · 正文 80~250
                                  字 · 3:4 竖图 3~20 张 · 单 SKU ≤ 5 篇
                                </div>
                              </div>
                              <Button
                                size="small"
                                icon={<ReloadOutlined />}
                                onClick={applyJdGraphicSopPreset}
                              >
                                恢复 SOP 推荐阈值
                              </Button>
                            </Flex>
                          </Card>

                          <Card
                            size="small"
                            variant="outlined"
                            title={
                              <Flex
                                justify="space-between"
                                align="center"
                                wrap
                                gap={8}
                              >
                                <span style={{ fontSize: 13 }}>
                                  一、种草标题字数与断句规范
                                </span>
                                <Tag
                                  color={
                                    titleRange.invalid
                                      ? 'error'
                                      : titleRange.active
                                        ? 'blue'
                                        : 'default'
                                  }
                                  style={{ margin: 0, fontSize: 11 }}
                                >
                                  {titleRange.text}
                                </Tag>
                              </Flex>
                            }
                            style={{ borderRadius: 10 }}
                            styles={{ body: { padding: 12 } }}
                          >
                            <Row gutter={[12, 12]}>
                              {renderNumField(
                                'minTitleWords',
                                '标题最少字数（字）',
                                '字',
                                '≥',
                                'SOP 下限 12 字，过短缺痛点/卖点易判低质',
                              )}
                              {renderNumField(
                                'maxTitleWords',
                                '标题最多字数（字）',
                                '字',
                                '≤',
                                'SOP 上限 20 字（黄金甜区 13~18 字，防移动端截断）',
                              )}
                              {renderSwitchField(
                                'forbidTitleSpaceBreak',
                                '标题禁空格充当断句',
                                '已禁用空格',
                                '不校验',
                                'SOP 铁律：中文间禁空格代标点，双分句用中文逗号或“｜”',
                              )}
                            </Row>
                          </Card>

                          <Card
                            size="small"
                            variant="outlined"
                            title={
                              <Flex
                                justify="space-between"
                                align="center"
                                wrap
                                gap={8}
                              >
                                <span style={{ fontSize: 13 }}>
                                  二、种草正文字数与标点规范
                                </span>
                                <Tag
                                  color={
                                    bodyRange.invalid
                                      ? 'error'
                                      : bodyRange.active
                                        ? 'blue'
                                        : 'default'
                                  }
                                  style={{ margin: 0, fontSize: 11 }}
                                >
                                  {bodyRange.text}
                                </Tag>
                              </Flex>
                            }
                            style={{ borderRadius: 10 }}
                            styles={{ body: { padding: 12 } }}
                          >
                            <Row gutter={[12, 12]}>
                              {renderNumField(
                                'minBodyWords',
                                '种草正文最低字数（字）',
                                '字',
                                '≥',
                                'SOP 三段式下限 80 字，防空洞短句水文',
                              )}
                              {renderNumField(
                                'maxBodyWords',
                                '种草正文最高字数（字）',
                                '字',
                                '≤',
                                'SOP 建议上限 250 字（甜区 110~210 字，防冗长搬运）',
                              )}
                              {renderSwitchField(
                                'requireBodyPunctuation',
                                '正文强制包含标点符号',
                                '强制标点',
                                '不校验',
                                'SOP 红线：全文无规范标点符号直接判低质',
                              )}
                            </Row>
                          </Card>

                          <Card
                            size="small"
                            variant="outlined"
                            title={
                              <Flex
                                justify="space-between"
                                align="center"
                                wrap
                                gap={8}
                              >
                                <span style={{ fontSize: 13 }}>
                                  三、3:4 组图张数与 SKU 产能管控
                                </span>
                                <Tag
                                  color={
                                    imgRange.invalid
                                      ? 'error'
                                      : imgRange.active
                                        ? 'blue'
                                        : 'default'
                                  }
                                  style={{ margin: 0, fontSize: 11 }}
                                >
                                  {imgRange.text}
                                </Tag>
                              </Flex>
                            }
                            style={{ borderRadius: 10 }}
                            styles={{ body: { padding: 12 } }}
                          >
                            <Row gutter={[12, 12]}>
                              {renderNumField(
                                'minImageCount',
                                '最少实拍图张数（张）',
                                '张',
                                '≥',
                                'SOP 要求 1 封面 + ≥2 内页，最少 3 张',
                              )}
                              {renderNumField(
                                'maxImageCount',
                                '最多实拍图张数（张）',
                                '张',
                                '≤',
                                'SOP 规定单篇最多 20 张（推荐 4~8 张）',
                              )}
                              {renderNumField(
                                'maxPostsPerSku',
                                '单 SKU 最多生成篇数（篇）',
                                '篇',
                                '≤',
                                'SOP 要求单 SKU 至多 5 篇不同创作方向',
                              )}
                              {renderSwitchField(
                                'requireSkuId',
                                '强制绑定京东商品 SKU',
                                '必填 SKU',
                                '选填',
                                '1 篇仅挂 1 个京东 SKU，禁止无货挂篇',
                              )}
                            </Row>
                          </Card>

                          <Card
                            size="small"
                            variant="outlined"
                            title={
                              <span style={{ fontSize: 13 }}>
                                四、跨词连读与合规拦截开关
                              </span>
                            }
                            style={{ borderRadius: 10 }}
                            styles={{ body: { padding: 12 } }}
                          >
                            <Row gutter={[12, 12]}>
                              {renderSwitchField(
                                'enableCrossWordScan',
                                '跨词连读去标点扫描',
                                '已开启扫描',
                                '未开启',
                                '拦截“冬日，治愈→日治”“宝藏，独立→藏独”等跨标点误伤',
                              )}
                              <Col span={12}>
                                <div style={fieldCardStyle}>
                                  <Flex
                                    justify="space-between"
                                    align="center"
                                    style={{ marginBottom: 4 }}
                                  >
                                    <Text
                                      style={{
                                        fontSize: 12.5,
                                        fontWeight: 600,
                                      }}
                                    >
                                      数据底库自动排重拦截
                                    </Text>
                                    <Tag
                                      color={
                                        bizForm.enableDatabankDedup
                                          ? 'green'
                                          : 'default'
                                      }
                                      style={{ margin: 0, fontSize: 11 }}
                                    >
                                      {bizForm.enableDatabankDedup
                                        ? '已开启拦截'
                                        : '已关闭'}
                                    </Tag>
                                  </Flex>
                                  <Text
                                    type="secondary"
                                    style={{
                                      display: 'block',
                                      fontSize: 11.5,
                                      marginBottom: 8,
                                    }}
                                  >
                                    入库前自动比对历史已发布 SKU 与标题底库
                                  </Text>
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
                          </Card>
                        </Flex>
                      </Col>
                    );
                  })()}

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

                {project.bizLine !== 'jd_graphic' && (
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
                          {bizForm.enableDatabankDedup
                            ? '已开启拦截'
                            : '已关闭'}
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
                )}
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
                  <Space size={8} wrap>
                    {parsedForbiddenWords.length > 0 && (
                      <Input
                        size="small"
                        allowClear
                        style={{ width: 170 }}
                        placeholder="搜索已配违禁词..."
                        value={forbiddenKeyword}
                        onChange={(e) => setForbiddenKeyword(e.target.value)}
                      />
                    )}
                    <Tag
                      color={
                        parsedForbiddenWords.length > 0 ? 'orange' : 'default'
                      }
                      style={{ margin: 0 }}
                    >
                      {forbiddenKeyword.trim()
                        ? `命中 ${matchedForbiddenWords.length} / ${parsedForbiddenWords.length} 词`
                        : `已解析 ${parsedForbiddenWords.length} 个词条`}
                    </Tag>
                  </Space>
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
                {matchedForbiddenWords.length > 0 && (
                  <Space size={[4, 4]} wrap style={{ marginTop: 8 }}>
                    {matchedForbiddenWords.slice(0, 12).map((w) => (
                      <Tag key={w} color="warning" style={{ margin: 0 }}>
                        {w}
                      </Tag>
                    ))}
                    {matchedForbiddenWords.length > 12 && (
                      <Text type="secondary" style={{ fontSize: 12 }}>
                        +{matchedForbiddenWords.length - 12} 个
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
