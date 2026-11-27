import { PageContainer } from '@ant-design/pro-components';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Alert,
  App,
  Button,
  Card,
  Col,
  Flex,
  Input,
  InputNumber,
  Row,
  Space,
  Spin,
  Switch,
  Tag,
  Typography,
} from 'antd';
import dayjs from 'dayjs';
import React, { useEffect, useMemo, useState } from 'react';
import { novelApi } from '@/services/novel/api';
import type { BizRuleConfig, GovernanceBizLine } from '@/services/novel/types';

const { Text } = Typography;
const { TextArea } = Input;

const BIZ_RULE_TITLES: Record<GovernanceBizLine, string> = {
  meituan_novel: '美团 · 美团小说准入与质检规则',
  jd_graphic: '京东 · 京东图文准入与质检规则',
  jd_video: '京东 · 京东视频准入与质检规则',
};

export const BizRulesView: React.FC<{
  bizLine: GovernanceBizLine;
  embedded?: boolean;
  /** 内联插入到卡片头部右侧的业务线切换器等扩展控件 */
  headerExtra?: React.ReactNode;
}> = ({ bizLine, embedded, headerExtra }) => {
  const { message } = App.useApp();
  const queryClient = useQueryClient();

  const [saving, setSaving] = useState(false);
  const [form, setForm] = useState<BizRuleConfig>({
    bizLine,
    minChapterWords: 0,
    minPublishChapters: 0,
    requireCoverOnPublish: false,
    minImageCount: 0,
    minBodyWords: 0,
    minDurationSec: 0,
    maxDurationSec: 0,
    requireSkuId: false,
    forbiddenWords: '',
    updatedBy: '',
    updatedAt: 0,
  });

  const { data: serverCfg, isLoading } = useQuery({
    queryKey: ['biz-rules', bizLine],
    queryFn: () => novelApi.getBizRules(bizLine),
  });

  useEffect(() => {
    if (serverCfg) {
      setForm(serverCfg);
    }
  }, [serverCfg]);

  const handleSave = async () => {
    setSaving(true);
    try {
      await novelApi.saveBizRules(bizLine, form);
      message.success('业务准入与质检规则已保存并即时生效');
      await queryClient.invalidateQueries({ queryKey: ['biz-rules', bizLine] });
    } finally {
      setSaving(false);
    }
  };

  const parsedForbiddenWords = useMemo(() => {
    return (form.forbiddenWords || '')
      .split(/[,，\n\r]+/)
      .map((w) => w.trim())
      .filter(Boolean);
  }, [form.forbiddenWords]);

  const rulePreviewItems = useMemo(() => {
    if (bizLine === 'meituan_novel') {
      return [
        {
          label: '单章最低字数',
          text:
            form.minChapterWords > 0
              ? `≥ ${form.minChapterWords.toLocaleString()} 字`
              : '不限制',
          active: form.minChapterWords > 0,
        },
        {
          label: '上架最低章节数',
          text:
            form.minPublishChapters > 0
              ? `≥ ${form.minPublishChapters} 章`
              : '不限制',
          active: form.minPublishChapters > 0,
        },
        {
          label: '上架封面要求',
          text: form.requireCoverOnPublish ? '强制校验封面' : '不限制',
          active: Boolean(form.requireCoverOnPublish),
        },
      ];
    }
    if (bizLine === 'jd_graphic') {
      return [
        {
          label: '最少实拍图张数',
          text:
            form.minImageCount > 0 ? `≥ ${form.minImageCount} 张` : '不限制',
          active: form.minImageCount > 0,
        },
        {
          label: '种草正文最低字数',
          text:
            form.minBodyWords > 0
              ? `≥ ${form.minBodyWords.toLocaleString()} 字`
              : '不限制',
          active: form.minBodyWords > 0,
        },
        {
          label: '关联京东 SKU',
          text: form.requireSkuId ? '必填绑定' : '选填',
          active: Boolean(form.requireSkuId),
        },
      ];
    }
    return [
      {
        label: '短视频最短时长',
        text:
          form.minDurationSec > 0 ? `≥ ${form.minDurationSec} 秒` : '不限制',
        active: form.minDurationSec > 0,
      },
      {
        label: '短视频最长时长',
        text:
          form.maxDurationSec > 0 ? `≤ ${form.maxDurationSec} 秒` : '不限制',
        active: form.maxDurationSec > 0,
      },
      {
        label: '关联京东 SKU',
        text: form.requireSkuId ? '必填绑定' : '选填',
        active: Boolean(form.requireSkuId),
      },
    ];
  }, [bizLine, form]);

  const inner = (
    <Row gutter={[16, 16]} align="stretch">
      <Col xs={24} xl={15}>
        <Card variant="outlined" style={{ borderRadius: 12, height: '100%' }}>
          {isLoading ? (
            <Flex justify="center" style={{ padding: 48 }}>
              <Spin />
            </Flex>
          ) : (
            <Flex vertical gap={20}>
              <Flex justify="space-between" align="center" wrap gap={10}>
                <Text strong style={{ fontSize: 15 }}>
                  {BIZ_RULE_TITLES[bizLine]}
                </Text>
                {headerExtra}
              </Flex>
              <Alert
                type="info"
                showIcon
                title="数值项设为 0 表示不限制；违禁词库支持英文逗号、中文逗号或换行分隔，保存或导入时会自动校验命中拦截。"
              />

              {bizLine === 'meituan_novel' && (
                <Row gutter={[16, 16]}>
                  <Col xs={24} sm={8}>
                    <div style={{ marginBottom: 6, fontWeight: 600 }}>
                      单章最低字数要求（字）
                    </div>
                    <InputNumber
                      style={{ width: '100%' }}
                      min={0}
                      precision={0}
                      value={form.minChapterWords}
                      onChange={(v) =>
                        setForm((p) => ({
                          ...p,
                          minChapterWords: Number(v || 0),
                        }))
                      }
                    />
                  </Col>
                  <Col xs={24} sm={8}>
                    <div style={{ marginBottom: 6, fontWeight: 600 }}>
                      美团上架最低章节数（章）
                    </div>
                    <InputNumber
                      style={{ width: '100%' }}
                      min={0}
                      precision={0}
                      value={form.minPublishChapters}
                      onChange={(v) =>
                        setForm((p) => ({
                          ...p,
                          minPublishChapters: Number(v || 0),
                        }))
                      }
                    />
                  </Col>
                  <Col xs={24} sm={8}>
                    <div style={{ marginBottom: 6, fontWeight: 600 }}>
                      上架前强制要求封面图
                    </div>
                    <Switch
                      checked={form.requireCoverOnPublish}
                      checkedChildren="开启校验"
                      unCheckedChildren="不限制"
                      onChange={(checked) =>
                        setForm((p) => ({
                          ...p,
                          requireCoverOnPublish: checked,
                        }))
                      }
                    />
                  </Col>
                </Row>
              )}

              {bizLine === 'jd_graphic' && (
                <Row gutter={[16, 16]}>
                  <Col xs={24} sm={8}>
                    <div style={{ marginBottom: 6, fontWeight: 600 }}>
                      最少实拍图上传张数（张）
                    </div>
                    <InputNumber
                      style={{ width: '100%' }}
                      min={0}
                      precision={0}
                      value={form.minImageCount}
                      onChange={(v) =>
                        setForm((p) => ({
                          ...p,
                          minImageCount: Number(v || 0),
                        }))
                      }
                    />
                  </Col>
                  <Col xs={24} sm={8}>
                    <div style={{ marginBottom: 6, fontWeight: 600 }}>
                      种草正文最低字数（字）
                    </div>
                    <InputNumber
                      style={{ width: '100%' }}
                      min={0}
                      precision={0}
                      value={form.minBodyWords}
                      onChange={(v) =>
                        setForm((p) => ({
                          ...p,
                          minBodyWords: Number(v || 0),
                        }))
                      }
                    />
                  </Col>
                  <Col xs={24} sm={8}>
                    <div style={{ marginBottom: 6, fontWeight: 600 }}>
                      强制填写关联京东 SKU
                    </div>
                    <Switch
                      checked={form.requireSkuId}
                      checkedChildren="必填 SKU"
                      unCheckedChildren="选填"
                      onChange={(checked) =>
                        setForm((p) => ({ ...p, requireSkuId: checked }))
                      }
                    />
                  </Col>
                </Row>
              )}

              {bizLine === 'jd_video' && (
                <Row gutter={[16, 16]}>
                  <Col xs={24} sm={8}>
                    <div style={{ marginBottom: 6, fontWeight: 600 }}>
                      短视频最短时长（秒）
                    </div>
                    <InputNumber
                      style={{ width: '100%' }}
                      min={0}
                      precision={0}
                      value={form.minDurationSec}
                      onChange={(v) =>
                        setForm((p) => ({
                          ...p,
                          minDurationSec: Number(v || 0),
                        }))
                      }
                    />
                  </Col>
                  <Col xs={24} sm={8}>
                    <div style={{ marginBottom: 6, fontWeight: 600 }}>
                      短视频最长时长（秒）
                    </div>
                    <InputNumber
                      style={{ width: '100%' }}
                      min={0}
                      precision={0}
                      value={form.maxDurationSec}
                      onChange={(v) =>
                        setForm((p) => ({
                          ...p,
                          maxDurationSec: Number(v || 0),
                        }))
                      }
                    />
                  </Col>
                  <Col xs={24} sm={8}>
                    <div style={{ marginBottom: 6, fontWeight: 600 }}>
                      强制填写关联京东 SKU
                    </div>
                    <Switch
                      checked={form.requireSkuId}
                      checkedChildren="必填 SKU"
                      unCheckedChildren="选填"
                      onChange={(checked) =>
                        setForm((p) => ({ ...p, requireSkuId: checked }))
                      }
                    />
                  </Col>
                </Row>
              )}

              <div>
                <div style={{ marginBottom: 6, fontWeight: 600 }}>
                  业务违禁词拦截词库（逗号或换行分隔）
                </div>
                <TextArea
                  rows={4}
                  value={form.forbiddenWords}
                  onChange={(e) =>
                    setForm((p) => ({ ...p, forbiddenWords: e.target.value }))
                  }
                />
              </div>

              <Flex justify="space-between" align="center" wrap gap={12}>
                <Button
                  type="primary"
                  loading={saving}
                  onClick={() => void handleSave()}
                >
                  保存业务规则设置
                </Button>
                {form.updatedAt > 0 && (
                  <Text type="secondary" style={{ fontSize: 12 }}>
                    最近更新：{form.updatedBy || '管理员'} ·{' '}
                    {dayjs(form.updatedAt).format('YYYY-MM-DD HH:mm:ss')}
                  </Text>
                )}
              </Flex>
            </Flex>
          )}
        </Card>
      </Col>

      <Col xs={24} xl={9}>
        <Card
          variant="outlined"
          style={{ borderRadius: 12, height: '100%' }}
          title="当前生效规则速览"
          extra={<Tag color="processing">保存即生效</Tag>}
        >
          <Flex vertical gap={12}>
            {rulePreviewItems.map((item) => (
              <Flex
                key={item.label}
                justify="space-between"
                align="center"
                style={{
                  padding: '10px 12px',
                  borderRadius: 8,
                  background: '#f8fafc',
                  border: '1px solid #f1f5f9',
                }}
              >
                <Text style={{ fontSize: 13 }}>{item.label}</Text>
                <Tag
                  color={item.active ? 'blue' : 'default'}
                  style={{ margin: 0 }}
                >
                  {item.text}
                </Tag>
              </Flex>
            ))}

            <div
              style={{
                padding: '10px 12px',
                borderRadius: 8,
                background: '#f8fafc',
                border: '1px solid #f1f5f9',
              }}
            >
              <Flex
                justify="space-between"
                align="center"
                style={{
                  marginBottom: parsedForbiddenWords.length > 0 ? 8 : 0,
                }}
              >
                <Text style={{ fontSize: 13 }}>违禁词拦截词库</Text>
                <Tag
                  color={parsedForbiddenWords.length > 0 ? 'orange' : 'default'}
                  style={{ margin: 0 }}
                >
                  {parsedForbiddenWords.length} 个词条
                </Tag>
              </Flex>
              {parsedForbiddenWords.length > 0 && (
                <Space size={[4, 4]} wrap>
                  {parsedForbiddenWords.slice(0, 10).map((w) => (
                    <Tag key={w} color="warning" style={{ margin: 0 }}>
                      {w}
                    </Tag>
                  ))}
                  {parsedForbiddenWords.length > 10 && (
                    <Text type="secondary" style={{ fontSize: 12 }}>
                      +{parsedForbiddenWords.length - 10} 个
                    </Text>
                  )}
                </Space>
              )}
            </div>

            <div
              style={{
                padding: '10px 12px',
                borderRadius: 8,
                background: '#f0fdf4',
                border: '1px solid #dcfce7',
                fontSize: 12.5,
                color: '#166534',
                lineHeight: 1.6,
              }}
            >
              <b>自动拦截节点：</b>
              所有新建、编辑、批量导入或提交上架/质检操作均会实时执行门槛与违禁词命中校验。
            </div>
          </Flex>
        </Card>
      </Col>
    </Row>
  );

  if (embedded) return inner;
  return (
    <PageContainer
      header={{
        title: '业务规则设置',
        subTitle:
          '设置本业务板块的真实准入阈值与违禁词拦截规则（保存后即时作用于所有新增/编辑/上架操作）',
      }}
    >
      {inner}
    </PageContainer>
  );
};
