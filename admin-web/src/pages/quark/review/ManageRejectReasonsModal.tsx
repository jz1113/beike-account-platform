import {
  DeleteOutlined,
  EditOutlined,
  PlusOutlined,
  UndoOutlined,
} from '@ant-design/icons';
import {
  App,
  Button,
  Flex,
  Input,
  Modal,
  Space,
  Typography,
  theme,
} from 'antd';
import React, { useEffect, useRef, useState } from 'react';
import {
  createDraftReasonItems,
  DEFAULT_REJECTION_OPTIONS,
  type DraftRejectReasonItem,
  validateSingleRejectReason,
} from './rejectReasonsHelper';

const { Text } = Typography;

export interface ManageRejectReasonsModalProps {
  open: boolean;
  reasons: string[];
  saving?: boolean;
  onCancel: () => void;
  onSave: (
    nextReasons: string[],
    draftItems: DraftRejectReasonItem[],
  ) => Promise<void> | void;
}

export const ManageRejectReasonsModal: React.FC<
  ManageRejectReasonsModalProps
> = ({ open, reasons, saving = false, onCancel, onSave }) => {
  const { token } = theme.useToken();
  const { message } = App.useApp();
  const seqRef = useRef(0);

  const [items, setItems] = useState<DraftRejectReasonItem[]>([]);
  const [newReason, setNewReason] = useState('');
  const [editingId, setEditingId] = useState<string | null>(null);
  const [editingText, setEditingText] = useState('');

  useEffect(() => {
    if (open) {
      seqRef.current += 1;
      setItems(createDraftReasonItems(reasons, `r${seqRef.current}`));
      setNewReason('');
      setEditingId(null);
      setEditingText('');
    }
  }, [open, reasons]);

  const handleAdd = () => {
    const res = validateSingleRejectReason(
      newReason,
      items.map((item) => item.text),
    );
    if (!res.ok) {
      message.warning(res.error);
      return;
    }
    seqRef.current += 1;
    setItems((prev) => [
      ...prev,
      { id: `new-${seqRef.current}`, text: res.value },
    ]);
    setNewReason('');
  };

  const handleStartEdit = (item: DraftRejectReasonItem) => {
    setEditingId(item.id);
    setEditingText(item.text);
  };

  const handleCommitEdit = (): DraftRejectReasonItem[] | null => {
    if (!editingId) return items;
    const otherTexts = items
      .filter((item) => item.id !== editingId)
      .map((item) => item.text);
    const res = validateSingleRejectReason(editingText, otherTexts);
    if (!res.ok) {
      message.warning(res.error);
      return null;
    }
    const nextItems = items.map((item) =>
      item.id === editingId ? { ...item, text: res.value } : item,
    );
    setItems(nextItems);
    setEditingId(null);
    setEditingText('');
    return nextItems;
  };

  const handleCancelEdit = () => {
    setEditingId(null);
    setEditingText('');
  };

  const handleDelete = (id: string) => {
    if (items.length <= 1) {
      message.warning('至少保留一项快捷驳回原因');
      return;
    }
    if (editingId === id) {
      setEditingId(null);
      setEditingText('');
    }
    setItems((prev) => prev.filter((item) => item.id !== id));
  };

  const handleResetDefaults = () => {
    seqRef.current += 1;
    setItems(
      createDraftReasonItems(DEFAULT_REJECTION_OPTIONS, `def${seqRef.current}`),
    );
    setEditingId(null);
    setEditingText('');
    setNewReason('');
  };

  const handleSave = async () => {
    if (saving) return;
    let nextItems = items;
    if (editingId !== null) {
      const committed = handleCommitEdit();
      if (!committed) return;
      nextItems = committed;
    }
    const trimmedNew = newReason.trim();
    if (trimmedNew) {
      const res = validateSingleRejectReason(
        trimmedNew,
        nextItems.map((item) => item.text),
      );
      if (!res.ok) {
        message.warning(res.error);
        return;
      }
      seqRef.current += 1;
      nextItems = [
        ...nextItems,
        { id: `new-${seqRef.current}`, text: res.value },
      ];
      setItems(nextItems);
      setNewReason('');
    }
    if (nextItems.length === 0) {
      message.warning('请至少保留一项快捷驳回原因');
      return;
    }
    if (nextItems.length > 30) {
      message.warning('快捷驳回原因最多支持 30 项');
      return;
    }
    await onSave(
      nextItems.map((item) => item.text),
      nextItems,
    );
  };

  return (
    <Modal
      centered
      destroyOnHidden
      width={520}
      zIndex={1100}
      title="管理快捷驳回原因"
      open={open}
      confirmLoading={saving}
      onCancel={() => {
        if (saving) return;
        onCancel();
      }}
      okText="保存"
      cancelText="取消"
      okButtonProps={{
        style: {
          height: 36,
          paddingInline: 18,
          borderRadius: 8,
          fontWeight: 600,
        },
      }}
      cancelButtonProps={{
        style: {
          height: 36,
          paddingInline: 16,
          borderRadius: 8,
        },
      }}
      styles={{
        header: { marginBottom: 12 },
        body: { paddingTop: 4, paddingBottom: 6 },
        footer: {
          marginTop: 16,
          paddingTop: 12,
          borderTop: `1px solid ${token.colorSplit}`,
        },
      }}
      onOk={() => void handleSave()}
    >
      <Flex vertical gap={12}>
        <Space.Compact style={{ width: '100%' }}>
          <Input
            value={newReason}
            maxLength={40}
            placeholder="输入新的快捷驳回原因，回车或点击添加（最多 40 字）"
            onChange={(e) => setNewReason(e.target.value)}
            onPressEnter={(e) => {
              e.preventDefault();
              handleAdd();
            }}
          />
          <Button type="primary" icon={<PlusOutlined />} onClick={handleAdd}>
            添加
          </Button>
        </Space.Compact>

        <Flex justify="space-between" align="center">
          <Text type="secondary" style={{ fontSize: 12 }}>
            共 {items.length} 项快捷驳回原因（最多 30 项，保存后立即生效）
          </Text>
          <Button
            type="link"
            size="small"
            icon={<UndoOutlined />}
            onClick={handleResetDefaults}
            style={{ paddingInline: 4 }}
          >
            恢复默认
          </Button>
        </Flex>

        <div
          style={{
            maxHeight: 340,
            overflowY: 'auto',
            borderRadius: 10,
            border: `1px solid ${token.colorBorderSecondary}`,
            background: token.colorFillQuaternary,
            padding: 8,
          }}
        >
          <Flex vertical gap={6} role="list">
            {items.map((item, idx) => {
              const isEditing = editingId === item.id;
              return (
                <Flex
                  key={item.id}
                  role="listitem"
                  align="center"
                  justify="space-between"
                  gap={8}
                  style={{
                    padding: '6px 10px',
                    borderRadius: 8,
                    background: token.colorBgContainer,
                    border: `1px solid ${isEditing ? token.colorPrimary : token.colorBorderSecondary}`,
                  }}
                >
                  <Flex align="center" gap={8} style={{ flex: 1, minWidth: 0 }}>
                    <span
                      style={{
                        width: 22,
                        height: 22,
                        borderRadius: 6,
                        background: token.colorFillTertiary,
                        color: token.colorTextSecondary,
                        fontSize: 11.5,
                        fontWeight: 600,
                        display: 'inline-flex',
                        alignItems: 'center',
                        justifyContent: 'center',
                        flexShrink: 0,
                        fontVariantNumeric: 'tabular-nums',
                      }}
                    >
                      {idx + 1}
                    </span>

                    {isEditing ? (
                      <Input
                        autoFocus
                        size="small"
                        maxLength={40}
                        value={editingText}
                        onChange={(e) => setEditingText(e.target.value)}
                        onKeyDown={(e) => {
                          if (e.key === 'Enter') {
                            e.preventDefault();
                            e.stopPropagation();
                            handleCommitEdit();
                          } else if (e.key === 'Escape') {
                            e.preventDefault();
                            e.stopPropagation();
                            handleCancelEdit();
                          }
                        }}
                      />
                    ) : (
                      <Text
                        ellipsis={{ tooltip: item.text }}
                        style={{
                          fontSize: 13,
                          color: token.colorText,
                          flex: 1,
                          minWidth: 0,
                        }}
                      >
                        {item.text}
                      </Text>
                    )}
                  </Flex>

                  <Space size={2} style={{ flexShrink: 0 }}>
                    {isEditing ? (
                      <>
                        <Button
                          type="primary"
                          size="small"
                          onClick={handleCommitEdit}
                        >
                          完成
                        </Button>
                        <Button size="small" onClick={handleCancelEdit}>
                          取消
                        </Button>
                      </>
                    ) : (
                      <>
                        <Button
                          type="text"
                          size="small"
                          icon={<EditOutlined />}
                          onClick={() => handleStartEdit(item)}
                        >
                          修改
                        </Button>
                        <Button
                          type="text"
                          size="small"
                          danger
                          icon={<DeleteOutlined />}
                          disabled={items.length <= 1}
                          onClick={() => handleDelete(item.id)}
                        >
                          删除
                        </Button>
                      </>
                    )}
                  </Space>
                </Flex>
              );
            })}
          </Flex>
        </div>
      </Flex>
    </Modal>
  );
};
