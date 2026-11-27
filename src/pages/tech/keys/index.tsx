import {
  CopyOutlined,
  EyeInvisibleOutlined,
  EyeOutlined,
  KeyOutlined,
} from '@ant-design/icons';
import type { ProColumns } from '@ant-design/pro-components';
import {
  ModalForm,
  PageContainer,
  ProFormSelect,
  ProFormSwitch,
  ProFormText,
  ProFormTextArea,
  ProTable,
} from '@ant-design/pro-components';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  App,
  Button,
  Col,
  Popconfirm,
  Row,
  Space,
  Switch,
  Tag,
  Typography,
} from 'antd';
import dayjs from 'dayjs';
import React, { useState } from 'react';
import { novelApi } from '@/services/novel/api';
import type { TechApiKey } from '@/services/novel/types';

const { Text } = Typography;

const CHANNEL_OPTIONS = [
  'AIGC大模型中台',
  '美团-小说业务',
  '夸克-账号引入业务',
  '京东-图文业务',
  '京东-视频业务',
  '对象存储与公共基础设施',
];

function maskSecret(s: string): string {
  if (!s) return '-';
  if (s.length <= 8) return '••••••••';
  return `${s.slice(0, 4)}••••••••••••${s.slice(-4)}`;
}

const TechKeysPage: React.FC = () => {
  const { message } = App.useApp();
  const queryClient = useQueryClient();

  const [modalOpen, setModalOpen] = useState(false);
  const [editing, setEditing] = useState<TechApiKey | null>(null);
  const [revealedIds, setRevealedIds] = useState<Record<number, boolean>>({});

  const { data: keys = [], isLoading } = useQuery({
    queryKey: ['tech-api-keys'],
    queryFn: () => novelApi.listTechKeys(),
  });

  const refreshAll = async () => {
    await queryClient.invalidateQueries({ queryKey: ['tech-api-keys'] });
  };

  const toggleReveal = (id: number) => {
    setRevealedIds((prev) => ({ ...prev, [id]: !prev[id] }));
  };

  const columns: ProColumns<TechApiKey>[] = [
    {
      title: '所属渠道 / 技术域',
      dataIndex: 'channel',
      width: 170,
      valueType: 'select',
      valueEnum: Object.fromEntries(
        CHANNEL_OPTIONS.map((c) => [c, { text: c }]),
      ),
      render: (_, r) => <Tag color="geekblue">{r.channel}</Tag>,
    },
    {
      title: '密钥凭证名称',
      dataIndex: 'name',
      width: 210,
      render: (_, r) => (
        <Space size={6}>
          <KeyOutlined style={{ color: '#fa8c16' }} />
          <Text strong>{r.name}</Text>
        </Space>
      ),
    },
    {
      title: '网关 Endpoint 地址',
      dataIndex: 'endpoint',
      width: 230,
      search: false,
      ellipsis: true,
      render: (_, r) => <Text code>{r.endpoint || '-'}</Text>,
    },
    {
      title: 'AppKey / AccessKey',
      dataIndex: 'appKey',
      width: 190,
      search: false,
      render: (_, r) => <Text copyable>{r.appKey || '-'}</Text>,
    },
    {
      title: 'AppSecret / API 密钥（脱敏保护）',
      dataIndex: 'appSecret',
      width: 260,
      search: false,
      render: (_, r) => {
        const shown = Boolean(revealedIds[r.id]);
        return (
          <Space size={6}>
            <Text code>{shown ? r.appSecret : maskSecret(r.appSecret)}</Text>
            <a onClick={() => toggleReveal(r.id)}>
              {shown ? <EyeInvisibleOutlined /> : <EyeOutlined />}
            </a>
            <a
              onClick={async () => {
                await navigator.clipboard.writeText(r.appSecret);
                message.success('密钥已复制到剪贴板');
              }}
            >
              <CopyOutlined />
            </a>
          </Space>
        );
      },
    },
    {
      title: '启用',
      dataIndex: 'enabled',
      width: 90,
      search: false,
      render: (_, r) => (
        <Switch
          checked={r.enabled}
          checkedChildren="启用"
          unCheckedChildren="停用"
          onChange={async (checked) => {
            await novelApi.saveTechKey({ ...r, enabled: checked });
            message.success(checked ? '密钥已启用' : '密钥已停用');
            await refreshAll();
          }}
        />
      ),
    },
    {
      title: '备注说明',
      dataIndex: 'remark',
      ellipsis: true,
      search: false,
    },
    {
      title: '更新时间',
      dataIndex: 'updatedAt',
      width: 150,
      search: false,
      render: (_, r) => dayjs(r.updatedAt).format('YYYY-MM-DD HH:mm'),
    },
    {
      title: '操作',
      valueType: 'option',
      width: 140,
      fixed: 'right',
      render: (_, record) => [
        <a
          key="edit"
          onClick={() => {
            setEditing(record);
            setModalOpen(true);
          }}
        >
          编辑
        </a>,
        <Popconfirm
          key="del"
          title={`确认删除密钥「${record.name}」？`}
          onConfirm={async () => {
            await novelApi.deleteTechKey(record.id);
            message.success('密钥记录已删除');
            await refreshAll();
          }}
        >
          <a style={{ color: '#ff4d4f' }}>删除</a>
        </Popconfirm>,
      ],
    },
  ];

  return (
    <PageContainer
      header={{
        title: 'API 密钥管理',
        subTitle: '集中管理大模型与各业务渠道开放平台密钥凭证',
      }}
    >
      <ProTable<TechApiKey>
        rowKey="id"
        loading={isLoading}
        columns={columns}
        dataSource={keys}
        scroll={{ x: 1420 }}
        search={{ labelWidth: 'auto' }}
        pagination={{ pageSize: 10 }}
        options={{ reload: () => void refreshAll(), density: true }}
        request={async (params) => {
          const res = keys.filter((k) => {
            if (params.channel && k.channel !== params.channel) return false;
            if (
              params.name &&
              !k.name.includes(params.name) &&
              !k.appKey.includes(params.name)
            ) {
              return false;
            }
            return true;
          });
          return { data: res, success: true, total: res.length };
        }}
        params={{
          stamp: keys
            .map((k) => `${k.id}:${k.enabled}:${k.updatedAt}`)
            .join(','),
        }}
        toolBarRender={() => [
          <Button
            key="add"
            type="primary"
            onClick={() => {
              setEditing(null);
              setModalOpen(true);
            }}
          >
            新增 API 密钥
          </Button>,
        ]}
      />

      <ModalForm<Partial<TechApiKey>>
        key={editing ? `edit-${editing.id}` : `new-${modalOpen}`}
        title={
          editing ? `编辑密钥：${editing.name}` : '登记新渠道 / 大模型 API 密钥'
        }
        open={modalOpen}
        onOpenChange={setModalOpen}
        width={620}
        modalProps={{ destroyOnHidden: true }}
        initialValues={
          editing || {
            channel: 'AIGC大模型中台',
            enabled: true,
          }
        }
        onFinish={async (values) => {
          await novelApi.saveTechKey({ ...editing, ...values });
          message.success('API 密钥凭证已加密保存');
          await refreshAll();
          return true;
        }}
      >
        <Row gutter={16}>
          <Col span={12}>
            <ProFormSelect
              name="channel"
              label="归属渠道 / 技术域"
              options={CHANNEL_OPTIONS.map((v) => ({ label: v, value: v }))}
              rules={[{ required: true }]}
            />
          </Col>
          <Col span={12}>
            <ProFormText
              name="name"
              label="凭证名称"
              rules={[{ required: true }]}
            />
          </Col>
          <Col span={18}>
            <ProFormText name="endpoint" label="接口 BaseURL / Endpoint" />
          </Col>
          <Col span={6}>
            <ProFormSwitch name="enabled" label="启用状态" />
          </Col>
          <Col span={12}>
            <ProFormText
              name="appKey"
              label="AppKey / ClientID"
              rules={[{ required: true }]}
            />
          </Col>
          <Col span={12}>
            <ProFormText.Password
              name="appSecret"
              label="AppSecret / SecretKey"
              rules={[{ required: true }]}
            />
          </Col>
        </Row>
        <ProFormTextArea
          name="extraConfig"
          label="扩展 JSON 配置"
          fieldProps={{ rows: 3, style: { fontFamily: 'monospace' } }}
        />
        <ProFormText name="remark" label="用途与安全备注" />
      </ModalForm>
    </PageContainer>
  );
};

export default TechKeysPage;
