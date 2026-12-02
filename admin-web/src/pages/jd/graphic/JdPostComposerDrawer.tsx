import {
  BulbOutlined,
  InboxOutlined,
  PictureOutlined,
  RobotOutlined,
} from '@ant-design/icons';
import {
  Alert,
  App,
  Button,
  Card,
  Checkbox,
  Col,
  Drawer,
  Flex,
  Form,
  Image,
  Input,
  Row,
  Select,
  Space,
  Tag,
  Typography,
  Upload,
} from 'antd';
import { useQuery } from '@tanstack/react-query';
import type { UploadFile } from 'antd/es/upload/interface';
import React, { useEffect, useMemo, useState } from 'react';
import { governanceApi } from '@/services/manage/governance';
import { buildJdImageUrl, jdApi } from '@/services/manage/jd';
import type {
  JdAiStatusInfo,
  JdContentItem,
  JdDirectionSlot,
  JdSkuPoolItem,
} from '@/services/manage/types';
import {
  countJdCopyWords,
  evaluateJdGraphicPost,
} from './jdGraphicSopRules';

const { Text } = Typography;

const GRAPHIC_CHANNELS = ['京东逛', '种草秀', '发现好货', '买家秀评测'];

function fileToDataUrl(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result || ''));
    reader.onerror = () => reject(reader.error || new Error('读取图片失败'));
    reader.readAsDataURL(file);
  });
}

interface JdPostComposerDrawerProps {
  open: boolean;
  sku?: JdSkuPoolItem | null;
  editing?: JdContentItem | null;
  initialSlot?: number;
  initialDirection?: JdDirectionSlot | null;
  autoTriggerAiDraft?: boolean;
  aiStatus?: JdAiStatusInfo | null;
  selectedSkillId?: number;
  onClose: () => void;
  onSaved: (saved: JdContentItem) => void;
}

export const JdPostComposerDrawer: React.FC<JdPostComposerDrawerProps> = ({
  open,
  sku,
  editing,
  initialSlot = 1,
  initialDirection,
  autoTriggerAiDraft = false,
  aiStatus,
  selectedSkillId,
  onClose,
  onSaved,
}) => {
  const { message } = App.useApp();
  const [form] = Form.useForm();
  const [saving, setSaving] = useState(false);
  const [aiDrafting, setAiDrafting] = useState(false);
  const [aiImgLoading, setAiImgLoading] = useState(false);
  const [mediaFileList, setMediaFileList] = useState<UploadFile[]>([]);
  const [replaceMedia, setReplaceMedia] = useState(false);
  const [aiPrompts, setAiPrompts] = useState<string[]>([]);
  const [overlayTags, setOverlayTags] = useState<string[]>([]);
  const [sampleImgUrls, setSampleImgUrls] = useState<string[]>([]);

  const watchedTitle = Form.useWatch('title', form) || '';
  const watchedBody = Form.useWatch('bodyText', form) || '';
  const watchedSlot = Form.useWatch('slotIndex', form) || initialSlot;
  const watchedDirTag = Form.useWatch('directionTag', form) || '';

  const { data: bizRules } = useQuery({
    queryKey: ['biz-rules', 'jd_graphic'],
    queryFn: () => governanceApi.getBizRules('jd_graphic'),
    enabled: open,
  });

  const mediaCountPreview = editing
    ? replaceMedia
      ? mediaFileList.length
      : (editing.mediaCount || 0) + mediaFileList.length
    : mediaFileList.length;

  const sopEval = useMemo(
    () =>
      evaluateJdGraphicPost(
        {
          title: watchedTitle,
          bodyText: watchedBody,
          mediaCount: mediaCountPreview,
          skuId: sku?.skuId || editing?.skuId || '',
          productName: sku?.skuName || editing?.productName || '',
          catL1: sku?.catL1 || editing?.catL1 || '',
          catL2: sku?.catL2 || editing?.catL2 || '',
          catL3: sku?.catL3 || editing?.catL3 || '',
        },
        sku,
        bizRules,
      ),
    [watchedTitle, watchedBody, mediaCountPreview, sku, editing, bizRules],
  );

  const minTitleLimit = bizRules?.minTitleWords ?? 12;
  const maxTitleLimit = bizRules?.maxTitleWords ?? 20;
  const minBodyLimit = bizRules?.minBodyWords ?? 80;
  const maxBodyLimit = bizRules?.maxBodyWords ?? 250;
  const minImgLimit = bizRules?.minImageCount ?? 3;
  const maxImgLimit = bizRules?.maxImageCount ?? 20;
  const titleHintText =
    minTitleLimit > 0 && maxTitleLimit > 0
      ? `规则 ${minTitleLimit}～${maxTitleLimit} 字`
      : minTitleLimit > 0
        ? `规则 ≥${minTitleLimit} 字`
        : maxTitleLimit > 0
          ? `规则 ≤${maxTitleLimit} 字`
          : '字数不限';
  const bodyHintText =
    minBodyLimit > 0 && maxBodyLimit > 0
      ? `规则 ${minBodyLimit}～${maxBodyLimit} 字`
      : minBodyLimit > 0
        ? `规则 ≥${minBodyLimit} 字`
        : maxBodyLimit > 0
          ? `规则 ≤${maxBodyLimit} 字`
          : '字数不限';
  const imgHintText =
    minImgLimit > 0 && maxImgLimit > 0
      ? `${minImgLimit}～${maxImgLimit} 张`
      : minImgLimit > 0
        ? `≥${minImgLimit} 张`
        : maxImgLimit > 0
          ? `≤${maxImgLimit} 张`
          : '张数不限';

  const handleAiDraft = async (
    slotIdxOverride?: number,
    dirTagOverride?: string,
    sceneOverride?: string,
  ) => {
    setAiDrafting(true);
    try {
      const localImageFiles = mediaFileList
        .flatMap((f) => (f.originFileObj ? [f.originFileObj as File] : []))
        .slice(0, 4);
      const localDataUrls = await Promise.all(
        localImageFiles.map((file) => fileToDataUrl(file).catch(() => '')),
      );
      const existingMediaUrls = (editing?.mediaFiles || []).map((mf) => mf.url);
      const draftImages = [
        ...localDataUrls.filter(Boolean),
        ...sampleImgUrls,
        ...existingMediaUrls,
      ].slice(0, 6);

      const res = await jdApi.runJdAiAssist({
        mode: 'draft_copy',
        skuPoolId: sku?.id,
        skuId: sku?.skuId || editing?.skuId,
        productName:
          form.getFieldValue('productName') ||
          sku?.collectedTitle ||
          sku?.skuName ||
          editing?.productName,
        category:
          form.getFieldValue('category') || sku?.catL1 || editing?.category,
        images: draftImages.length > 0 ? draftImages : undefined,
        slotIndex: slotIdxOverride ?? watchedSlot,
        directionTag: dirTagOverride ?? watchedDirTag,
        scenePlan: sceneOverride ?? initialDirection?.scenePlan,
        skillId: selectedSkillId || undefined,
      });
      if (res.title) form.setFieldValue('title', res.title);
      if (res.bodyText) form.setFieldValue('bodyText', res.bodyText);
      if (Array.isArray(res.imagePrompts)) setAiPrompts(res.imagePrompts);
      if (Array.isArray(res.overlayTags)) setOverlayTags(res.overlayTags);
      if (!res.title && res.rawContent) {
        form.setFieldValue('bodyText', res.rawContent);
      }
      message.success(`AI 已按 SOP 起稿完成（${res.model || '大模型'}）`);
    } catch (err) {
      message.error(err instanceof Error ? err.message : 'AI 起稿失败');
    } finally {
      setAiDrafting(false);
    }
  };

  useEffect(() => {
    if (!open) return;
    setMediaFileList([]);
    setReplaceMedia(false);
    setAiPrompts([]);
    setOverlayTags([]);
    setSampleImgUrls([]);

    if (editing) {
      form.setFieldsValue({
        skuId: editing.skuId,
        productName: editing.productName,
        productUrl: editing.productUrl,
        category: editing.category || sku?.catL1 || '电脑、办公',
        channel: editing.channel || GRAPHIC_CHANNELS[0],
        slotIndex: editing.slotIndex || 1,
        directionTag: editing.directionTag || '',
        title: editing.title,
        bodyText: editing.bodyText,
        onlineContentId: editing.onlineContentId,
      });
    } else {
      const dir =
        initialDirection ||
        sku?.directions?.find((d) => d.slotIndex === initialSlot) ||
        null;
      form.setFieldsValue({
        skuId: sku?.skuId || '',
        productName: sku?.collectedTitle || sku?.skuName || '',
        productUrl: sku?.productUrl || '',
        category: sku?.catL1 || '电脑、办公',
        channel: GRAPHIC_CHANNELS[0],
        slotIndex: initialSlot,
        directionTag: dir?.directionTag || `方向 #${initialSlot}`,
        title: dir?.titleSuggestion || '',
        bodyText: '',
        onlineContentId: '',
      });
      if (autoTriggerAiDraft && sku) {
        void handleAiDraft(
          initialSlot,
          dir?.directionTag || `方向 #${initialSlot}`,
          dir?.scenePlan || '',
        );
      }
    }
  }, [open, editing, sku, initialSlot, initialDirection, autoTriggerAiDraft]);

  const handleGenerateSampleImage = async (promptText?: string) => {
    setAiImgLoading(true);
    try {
      const task = await jdApi.runJdAiAssist({
        mode: 'sample_image',
        skuPoolId: sku?.id,
        skuId: sku?.skuId || editing?.skuId,
        slotIndex: watchedSlot,
        directionTag: watchedDirTag,
        scenePlan: initialDirection?.scenePlan,
        imagePrompt: promptText || aiPrompts[0] || '',
      });
      if (task.resultUrls && task.resultUrls.length > 0) {
        setSampleImgUrls((prev) => [...prev, ...(task.resultUrls || [])]);
        message.success('3:4 打样概念图生成成功');
        return;
      }
      if (!task.taskId) {
        message.info('已提交生图任务，请稍后查看');
        return;
      }
      message.loading({
        content: '正在等待 AI 生图出图（3:4 竖版）...',
        key: 'jd-ai-img',
        duration: 0,
      });
      for (let i = 0; i < 18; i++) {
        await new Promise((resolve) => {
          setTimeout(resolve, 2500);
        });
        const polled = await jdApi.getJdAiTask(task.taskId);
        if (polled.status === 'SUCCEEDED' && polled.resultUrls?.length) {
          const urls = polled.resultUrls;
          setSampleImgUrls((prev) => [...prev, ...urls]);
          message.success({
            content: '3:4 打样概念图已生成',
            key: 'jd-ai-img',
          });
          return;
        }
        if (polled.status === 'FAILED') {
          message.error({
            content: polled.errorMsg || 'AI 生图失败',
            key: 'jd-ai-img',
          });
          return;
        }
      }
      message.warning({
        content: `生图仍在后台运行（任务 ${task.taskId}）`,
        key: 'jd-ai-img',
      });
    } catch (err) {
      message.error({
        content: err instanceof Error ? err.message : '提交生图失败',
        key: 'jd-ai-img',
      });
    } finally {
      setAiImgLoading(false);
    }
  };

  const handleSubmit = async () => {
    const values = await form.validateFields();
    const rawFiles: File[] = mediaFileList.flatMap((f) =>
      f.originFileObj ? [f.originFileObj as File] : [],
    );
    setSaving(true);
    try {
      const saved = await jdApi.saveJdItem(
        'graphic',
        {
          id: editing?.id,
          ...values,
          catL1: sku?.catL1 || editing?.catL1 || values.category,
          catL2: sku?.catL2 || editing?.catL2 || '',
          catL3: sku?.catL3 || editing?.catL3 || '',
          skuPoolId: sku?.id || editing?.skuPoolId,
          assignDate: sku?.assignDate || editing?.assignDate,
        },
        {
          files: rawFiles,
          replaceMedia: editing ? replaceMedia : false,
        },
      );
      message.success(
        editing ? '图文成片已更新' : '图文成片已入库并进入质检队列',
      );
      onSaved(saved);
      onClose();
    } finally {
      setSaving(false);
    }
  };

  const maxSlots = Math.min(5, Math.max(1, sku?.maxCount || 5));

  return (
    <Drawer
      title={
        editing
          ? `编辑图文成片 · ${editing.itemCode}`
          : `创作京东种草图文（槽位 #${watchedSlot} / 上限 ${maxSlots}）`
      }
      size={740}
      open={open}
      onClose={onClose}
      destroyOnHidden
      extra={
        <Space>
          <Button onClick={onClose}>取消</Button>
          <Button
            type="primary"
            loading={saving}
            onClick={() => void handleSubmit()}
          >
            保存提交质检
          </Button>
        </Space>
      }
    >
      <Flex vertical gap={14}>
        {/* AI 协同工具条 */}
        <Card
          size="small"
          variant="outlined"
          style={{
            borderRadius: 10,
            background:
              'linear-gradient(135deg, rgba(239,246,255,0.85), rgba(248,250,252,0.95))',
          }}
          styles={{ body: { padding: '10px 14px' } }}
        >
          <Flex justify="space-between" align="center" wrap="wrap" gap={8}>
            <Space size={8} wrap>
              <RobotOutlined style={{ color: '#1d4ed8' }} />
              <Text strong style={{ fontSize: 13 }}>
                AI 前期打样协同
              </Text>
              <Tag color="blue" style={{ margin: 0, fontSize: 11 }}>
                {selectedSkillId
                  ? `Skill #${selectedSkillId}`
                  : aiStatus?.engineMode === 'skill_ready'
                    ? '已就绪 Skill'
                    : '内置 SOP 预研引擎'}
              </Tag>
            </Space>
            <Space size={8} wrap>
              <Button
                size="small"
                type="primary"
                icon={<BulbOutlined />}
                loading={aiDrafting}
                onClick={() => void handleAiDraft()}
              >
                AI 一键起稿（标题+正文+分镜）
              </Button>
              <Button
                size="small"
                icon={<PictureOutlined />}
                loading={aiImgLoading}
                onClick={() => void handleGenerateSampleImage()}
              >
                AI 3:4 概念打样图
              </Button>
            </Space>
          </Flex>
          {aiStatus && (
            <div style={{ marginTop: 6, fontSize: 11.5, color: '#64748b' }}>
              后台锁定模型：文案 {aiStatus.copywritingModel || aiStatus.chatModel || '-'} · 提示词{' '}
              {aiStatus.promptGenModel || aiStatus.copywritingModel || aiStatus.chatModel || '-'} · 绘图{' '}
              {aiStatus.imageModel || '-'}（{aiStatus.imageRatio || '3:4'}）
            </div>
          )}

          {(aiPrompts.length > 0 || overlayTags.length > 0) && (
            <div
              style={{
                marginTop: 10,
                paddingTop: 8,
                borderTop: '1px dashed #cbd5e1',
              }}
            >
              {overlayTags.length > 0 && (
                <Flex gap={6} wrap="wrap" style={{ marginBottom: 6 }}>
                  <Text type="secondary" style={{ fontSize: 12 }}>
                    建议花字：
                  </Text>
                  {overlayTags.map((tg) => (
                    <Tag key={tg} color="purple" style={{ margin: 0 }}>
                      {tg}
                    </Tag>
                  ))}
                </Flex>
              )}
              {aiPrompts.map((p, idx) => (
                <Flex
                  key={p}
                  justify="space-between"
                  align="center"
                  gap={8}
                  style={{ fontSize: 12, color: '#475569', marginTop: 4 }}
                >
                  <span>
                    <b>图{idx + 1}提示词：</b>
                    {p}
                  </span>
                  <Button
                    size="small"
                    type="link"
                    style={{ padding: 0, flexShrink: 0 }}
                    loading={aiImgLoading}
                    onClick={() => void handleGenerateSampleImage(p)}
                  >
                    打样出图
                  </Button>
                </Flex>
              ))}
            </div>
          )}

          {sampleImgUrls.length > 0 && (
            <div style={{ marginTop: 10 }}>
              <Text
                type="secondary"
                style={{ fontSize: 12, display: 'block', marginBottom: 6 }}
              >
                AI 3:4 打样样张（前期效果验证，可右键保存后随组图上传）：
              </Text>
              <Image.PreviewGroup>
                <Space wrap size={8}>
                  {sampleImgUrls.map((u, idx) => (
                    <Image
                      key={u}
                      width={90}
                      height={120}
                      src={buildJdImageUrl(u)}
                      alt={`AI打样图${idx + 1}`}
                      style={{ objectFit: 'cover', borderRadius: 6 }}
                    />
                  ))}
                </Space>
              </Image.PreviewGroup>
            </div>
          )}
        </Card>

        {/* SOP 实时文本体检条 */}
        {sopEval.issues.length > 0 && (
          <Alert
            type={
              sopEval.issues.some((i) => i.severity === 'error')
                ? 'error'
                : 'warning'
            }
            showIcon
            title={`SOP 实时体检 ${sopEval.score} 分（标题 ${sopEval.titleLength} 字 · 正文 ${sopEval.bodyLength} 字 · 配图 ${mediaCountPreview} 张）`}
            description={
              <Flex vertical gap={2}>
                {sopEval.issues.slice(0, 5).map((iss) => (
                  <div key={iss.id} style={{ fontSize: 12 }}>
                    [{iss.dimension}] {iss.message}
                  </div>
                ))}
              </Flex>
            }
          />
        )}

        <Form form={form} layout="vertical">
          <Row gutter={12}>
            <Col span={8}>
              <Form.Item name="skuId" label="绑定京东 SKU">
                <Input disabled={Boolean(sku)} />
              </Form.Item>
            </Col>
            <Col span={8}>
              <Form.Item name="slotIndex" label="画廊槽位（最多5条）">
                <Select
                  options={Array.from({ length: maxSlots }, (_, i) => ({
                    label: `槽位 #${i + 1}${i === 0 ? '（画廊主位）' : ''}`,
                    value: i + 1,
                  }))}
                />
              </Form.Item>
            </Col>
            <Col span={8}>
              <Form.Item name="directionTag" label="差异化方向标签">
                <Input placeholder="如：桌面实测 / 开箱详情" />
              </Form.Item>
            </Col>
          </Row>

          <Row gutter={12}>
            <Col span={12}>
              <Form.Item name="productName" label="商品名称">
                <Input />
              </Form.Item>
            </Col>
            <Col span={6}>
              <Form.Item
                name="category"
                label="一级类目"
                rules={[{ required: true }]}
              >
                <Input />
              </Form.Item>
            </Col>
            <Col span={6}>
              <Form.Item
                name="channel"
                label="投放阵地"
                rules={[{ required: true }]}
              >
                <Select
                  options={GRAPHIC_CHANNELS.map((c) => ({
                    label: c,
                    value: c,
                  }))}
                />
              </Form.Item>
            </Col>
          </Row>

          <Form.Item
            name="title"
            label={`种草标题（${titleHintText}，当前折算 ${countJdCopyWords(watchedTitle)} 字 · 严禁用空格断句）`}
            rules={[{ required: true, message: '请填写种草标题' }]}
          >
            <Input maxLength={60} showCount />
          </Form.Item>

          <Form.Item
            name="bodyText"
            label={`种草正文（${bodyHintText}三段式，当前折算 ${countJdCopyWords(watchedBody)} 字 · 严禁 AI 套话与照抄商详）`}
          >
            <Input.TextArea rows={6} showCount maxLength={3000} />
          </Form.Item>

          <Form.Item label={`上传 3:4 竖版组图（SOP 要求 1440×1920 px，${imgHintText}，四周留 8%～10% 安全边距）`}>
            {editing && editing.mediaCount > 0 && (
              <div style={{ marginBottom: 8 }}>
                <Checkbox
                  checked={replaceMedia}
                  onChange={(e) => setReplaceMedia(e.target.checked)}
                >
                  替换当前已上传的 {editing.mediaCount} 张图片（不勾选则追加）
                </Checkbox>
              </div>
            )}
            <Upload.Dragger
              multiple
              accept=".jpg,.jpeg,.png,.webp,.gif"
              fileList={mediaFileList}
              beforeUpload={() => false}
              onChange={({ fileList }) => setMediaFileList(fileList)}
            >
              <p className="ant-upload-drag-icon">
                <InboxOutlined />
              </p>
              <p className="ant-upload-text">
                点击或拖拽 3:4 种草实拍/成片组图到此区域
              </p>
              <p className="ant-upload-hint">
                第 1 张默认作为画廊封面，支持多图排序与上下切换预览
              </p>
            </Upload.Dragger>
          </Form.Item>

          <Row gutter={12}>
            <Col span={14}>
              <Form.Item name="productUrl" label="京东商详页链接">
                <Input />
              </Form.Item>
            </Col>
            <Col span={10}>
              <Form.Item name="onlineContentId" label="线上内容 ID（选填）">
                <Input />
              </Form.Item>
            </Col>
          </Row>
        </Form>
      </Flex>
    </Drawer>
  );
};
