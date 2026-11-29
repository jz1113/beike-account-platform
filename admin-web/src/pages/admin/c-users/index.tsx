import {
  MailOutlined,
  SafetyCertificateOutlined,
  SaveOutlined,
  SendOutlined,
} from '@ant-design/icons';
import { PageContainer } from '@ant-design/pro-components';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  App,
  Button,
  Card,
  Col,
  Divider,
  Flex,
  Form,
  Input,
  InputNumber,
  Row,
  Select,
  Space,
  Switch,
  Typography,
} from 'antd';
import React, { useEffect, useState } from 'react';

const { Text } = Typography;

interface AuthPolicyDTO {
  requireEmailCodeOnRegister: boolean;
  smtpConfigured: boolean;
  allowPublicRegister?: boolean;
  requireMembershipForByok?: boolean;
}

interface SmtpConfigDTO {
  smtpHost: string;
  smtpPort: number;
  smtpSecure: 'ssl' | 'starttls' | 'none' | string;
  smtpUser: string;
  smtpFrom: string;
  hasPassword: boolean;
  source: string;
}

async function requestAdminJson<T>(
  url: string,
  init?: RequestInit,
): Promise<T> {
  const res = await fetch(url, {
    credentials: 'include',
    headers: { 'Content-Type': 'application/json', ...(init?.headers || {}) },
    ...init,
  });
  const body = (await res.json().catch(() => ({}))) as {
    success?: boolean;
    error?: string;
    message?: string;
  } & T;
  if (!res.ok || body.success === false) {
    throw new Error(body.error || body.message || `请求失败 (${res.status})`);
  }
  return body;
}

const AdminSettingsPage: React.FC = () => {
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const [smtpForm] = Form.useForm<SmtpConfigDTO & { smtpPass?: string }>();
  const [savingPolicy, setSavingPolicy] = useState(false);
  const [savingSmtp, setSavingSmtp] = useState(false);
  const [testingSmtp, setTestingSmtp] = useState(false);
  const [testEmail, setTestEmail] = useState('');

  const [policyDraft, setPolicyDraft] = useState<AuthPolicyDTO>({
    requireEmailCodeOnRegister: false,
    smtpConfigured: false,
    allowPublicRegister: false,
    requireMembershipForByok: false,
  });

  const { data: authPolicy } = useQuery({
    queryKey: ['admin-sys-auth-policy'],
    queryFn: async () => {
      const res = await requestAdminJson<{ authPolicy: AuthPolicyDTO }>(
        '/api/admin/system/auth-policy',
      );
      return res.authPolicy;
    },
  });

  const { data: smtp } = useQuery({
    queryKey: ['admin-sys-smtp'],
    queryFn: async () => {
      const res = await requestAdminJson<{ smtp: SmtpConfigDTO }>(
        '/api/admin/system/smtp',
      );
      return res.smtp;
    },
  });

  useEffect(() => {
    if (authPolicy) {
      setPolicyDraft(authPolicy);
    }
  }, [authPolicy]);

  useEffect(() => {
    if (smtp) {
      smtpForm.setFieldsValue({
        smtpHost: smtp.smtpHost || '',
        smtpPort: smtp.smtpPort || 465,
        smtpSecure: smtp.smtpSecure || 'ssl',
        smtpUser: smtp.smtpUser || '',
        smtpFrom: smtp.smtpFrom || '',
        smtpPass: '',
      });
    }
  }, [smtp, smtpForm]);

  const handleSavePolicy = async () => {
    setSavingPolicy(true);
    try {
      await requestAdminJson('/api/admin/system/auth-policy', {
        method: 'PUT',
        body: JSON.stringify({
          allowPublicRegister: Boolean(policyDraft.allowPublicRegister),
          requireEmailCodeOnRegister: Boolean(
            policyDraft.requireEmailCodeOnRegister,
          ),
          requireMembershipForByok: Boolean(
            policyDraft.requireMembershipForByok,
          ),
        }),
      });
      message.success('门户注册与访问策略已保存');
      await queryClient.invalidateQueries({
        queryKey: ['admin-sys-auth-policy'],
      });
    } catch (err) {
      message.error(err instanceof Error ? err.message : '保存失败');
    } finally {
      setSavingPolicy(false);
    }
  };

  const handleSaveSmtp = async (
    values: SmtpConfigDTO & { smtpPass?: string },
  ) => {
    setSavingSmtp(true);
    try {
      await requestAdminJson('/api/admin/system/smtp', {
        method: 'PUT',
        body: JSON.stringify({
          smtpHost: (values.smtpHost || '').trim(),
          smtpPort: Number(values.smtpPort || 465),
          smtpSecure: values.smtpSecure || 'ssl',
          smtpUser: (values.smtpUser || '').trim(),
          smtpFrom: (values.smtpFrom || '').trim(),
          ...(values.smtpPass ? { smtpPass: values.smtpPass } : {}),
        }),
      });
      message.success('SMTP 发信配置已保存');
      smtpForm.setFieldValue('smtpPass', '');
      await queryClient.invalidateQueries({ queryKey: ['admin-sys-smtp'] });
    } catch (err) {
      message.error(err instanceof Error ? err.message : '保存失败');
    } finally {
      setSavingSmtp(false);
    }
  };

  const handleTestSmtp = async () => {
    if (!testEmail.trim()) {
      message.warning('请输入接收测试邮件的邮箱地址');
      return;
    }
    setTestingSmtp(true);
    try {
      await requestAdminJson('/api/admin/system/smtp/test', {
        method: 'POST',
        body: JSON.stringify({ to: testEmail.trim() }),
      });
      message.success(`测试邮件已发送至 ${testEmail.trim()}`);
    } catch (err) {
      message.error(err instanceof Error ? err.message : '发送测试邮件失败');
    } finally {
      setTestingSmtp(false);
    }
  };

  return (
    <PageContainer header={{ title: false, breadcrumb: {} }}>
      <Row gutter={[16, 16]}>
        <Col xs={24} lg={11}>
          <Card
            size="small"
            variant="outlined"
            style={{ borderRadius: 12, height: '100%' }}
            title={
              <Space size={8}>
                <SafetyCertificateOutlined />
                <span>门户注册与访问策略</span>
              </Space>
            }
            extra={
              <Button
                type="primary"
                size="small"
                icon={<SaveOutlined />}
                loading={savingPolicy}
                onClick={handleSavePolicy}
              >
                保存策略
              </Button>
            }
          >
            <Flex vertical gap={16} style={{ paddingTop: 4 }}>
              <Flex justify="space-between" align="center" gap={12}>
                <div>
                  <Text strong>允许公众自助注册</Text>
                  <div>
                    <Text type="secondary" style={{ fontSize: 12 }}>
                      当前为企业内部使用阶段建议保持关闭；仅内部员工与白名单供应商登录
                    </Text>
                  </div>
                </div>
                <Switch
                  checked={Boolean(policyDraft.allowPublicRegister)}
                  onChange={(checked) =>
                    setPolicyDraft((prev) => ({
                      ...prev,
                      allowPublicRegister: checked,
                    }))
                  }
                />
              </Flex>

              <Divider style={{ margin: 0 }} />

              <Flex justify="space-between" align="center" gap={12}>
                <div>
                  <Text strong>注册/找回密码强制邮箱验证码</Text>
                  <div>
                    <Text type="secondary" style={{ fontSize: 12 }}>
                      开启前需确保右侧 SMTP 邮件服务已正确配置并探测通过
                    </Text>
                  </div>
                </div>
                <Switch
                  checked={Boolean(policyDraft.requireEmailCodeOnRegister)}
                  onChange={(checked) =>
                    setPolicyDraft((prev) => ({
                      ...prev,
                      requireEmailCodeOnRegister: checked,
                    }))
                  }
                />
              </Flex>

              <Divider style={{ margin: 0 }} />

              <Flex justify="space-between" align="center" gap={12}>
                <div>
                  <Text strong>C 端自定义 API Key（BYOK）限会员开放</Text>
                  <div>
                    <Text type="secondary" style={{ fontSize: 12 }}>
                      预留能力开关，待后续面向大众收费时统一开启会员鉴权
                    </Text>
                  </div>
                </div>
                <Switch
                  checked={Boolean(policyDraft.requireMembershipForByok)}
                  onChange={(checked) =>
                    setPolicyDraft((prev) => ({
                      ...prev,
                      requireMembershipForByok: checked,
                    }))
                  }
                />
              </Flex>
            </Flex>
          </Card>
        </Col>

        <Col xs={24} lg={13}>
          <Card
            size="small"
            variant="outlined"
            style={{ borderRadius: 12 }}
            title={
              <Space size={8}>
                <MailOutlined />
                <span>SMTP 邮件发信配置</span>
              </Space>
            }
          >
            <Form
              form={smtpForm}
              layout="vertical"
              onFinish={handleSaveSmtp}
              requiredMark={false}
            >
              <Row gutter={12}>
                <Col xs={24} sm={12}>
                  <Form.Item
                    name="smtpHost"
                    label="SMTP 服务器"
                    rules={[{ required: true, message: '请填写服务器域名' }]}
                  >
                    <Input placeholder="smtp.exmail.qq.com" />
                  </Form.Item>
                </Col>
                <Col xs={12} sm={6}>
                  <Form.Item
                    name="smtpPort"
                    label="端口"
                    rules={[{ required: true }]}
                  >
                    <InputNumber
                      style={{ width: '100%' }}
                      min={1}
                      max={65535}
                    />
                  </Form.Item>
                </Col>
                <Col xs={12} sm={6}>
                  <Form.Item name="smtpSecure" label="加密方式">
                    <Select
                      options={[
                        { value: 'ssl', label: 'SSL' },
                        { value: 'starttls', label: 'STARTTLS' },
                        { value: 'none', label: '明文' },
                      ]}
                    />
                  </Form.Item>
                </Col>
                <Col xs={24} sm={12}>
                  <Form.Item name="smtpUser" label="发信账号">
                    <Input placeholder="noreply@company.com" />
                  </Form.Item>
                </Col>
                <Col xs={24} sm={12}>
                  <Form.Item
                    name="smtpPass"
                    label={
                      smtp?.hasPassword
                        ? '授权密码（已配置，留空保持不变）'
                        : '授权密码'
                    }
                  >
                    <Input.Password placeholder="输入 SMTP 授权码" />
                  </Form.Item>
                </Col>
                <Col span={24}>
                  <Form.Item name="smtpFrom" label="发件人展示名称与地址">
                    <Input placeholder="贝壳AGI <noreply@company.com>" />
                  </Form.Item>
                </Col>
              </Row>

              <Flex justify="space-between" align="center" wrap gap={10}>
                <Space.Compact style={{ width: 280 }}>
                  <Input
                    value={testEmail}
                    onChange={(e) => setTestEmail(e.target.value)}
                    placeholder="输入收件箱验证连通"
                  />
                  <Button
                    icon={<SendOutlined />}
                    loading={testingSmtp}
                    onClick={handleTestSmtp}
                  >
                    测试发送
                  </Button>
                </Space.Compact>

                <Button
                  type="primary"
                  htmlType="submit"
                  icon={<SaveOutlined />}
                  loading={savingSmtp}
                >
                  保存 SMTP 配置
                </Button>
              </Flex>
            </Form>
          </Card>
        </Col>
      </Row>
    </PageContainer>
  );
};

export default AdminSettingsPage;
