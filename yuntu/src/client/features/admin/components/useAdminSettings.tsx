import type {
  AdminAuthPolicyDTO,
  AdminIdentity,
  PricingSetting,
  SMTPConfigDTO,
} from '@shared/contracts/admin';
import { useEffect, useState, type FormEvent } from 'react';
import { saveAdminAuthPolicy, saveAdminSMTP, testAdminSMTP, updatePricingSetting } from '../api/adminClient';

export type AdminSettingsSectionId = 'policy' | 'smtp' | 'pricing' | 'account';

export interface Props {
  admin: AdminIdentity;
  section: AdminSettingsSectionId;
  smtp: SMTPConfigDTO | null;
  authPolicy: AdminAuthPolicyDTO | null;
  pricingSetting: PricingSetting | null;
  onChangeSection: (section: AdminSettingsSectionId) => void;
  onRefresh: () => Promise<void>;
  onLogout: () => void;
}

export function useAdminSettings({
  admin,
  section,
  smtp,
  authPolicy,
  pricingSetting,
  onChangeSection,
  onRefresh,
  onLogout,
}: Props) {
  const [host, setHost] = useState('');
  const [port, setPort] = useState('465');
  const [secure, setSecure] = useState('ssl');
  const [user, setUser] = useState('');
  const [pass, setPass] = useState('');
  const [from, setFrom] = useState('');
  const [clearPassword, setClearPassword] = useState(false);

  const [testTo, setTestTo] = useState('');
  const [saving, setSaving] = useState(false);
  const [savingPolicy, setSavingPolicy] = useState(false);
  const [testing, setTesting] = useState(false);

  const [pointsPerYuan, setPointsPerYuan] = useState('10');
  const [usdToCnyRate, setUsdToCnyRate] = useState('7.25');
  const [minMarginPct, setMinMarginPct] = useState('30');
  const [strategy, setStrategy] = useState<'cost_first' | 'priority_first'>('cost_first');
  const [lowBalanceYuan, setLowBalanceYuan] = useState('20');
  const [savingGlobal, setSavingGlobal] = useState(false);

  const [notice, setNotice] = useState<{ ok: boolean; text: string } | null>(null);

  useEffect(() => {
    if (!smtp) return;
    setHost(smtp.smtpHost || '');
    setPort(String(smtp.smtpPort || 465));
    setSecure(smtp.smtpSecure || 'ssl');
    setUser(smtp.smtpUser || '');
    setFrom(smtp.smtpFrom || '');
    setPass('');
    setClearPassword(false);
  }, [smtp]);

  useEffect(() => {
    if (!pricingSetting) return;
    setPointsPerYuan(String(pricingSetting.pointsPerYuan || 10));
    setUsdToCnyRate(String(pricingSetting.usdToCnyRate || 7.25));
    setMinMarginPct(String((pricingSetting.minMarginBp / 100).toFixed(1).replace(/\.0$/, '')));
    setStrategy(pricingSetting.strategy === 'priority_first' ? 'priority_first' : 'cost_first');
    setLowBalanceYuan(String((pricingSetting.lowBalanceCents / 100).toFixed(0)));
  }, [pricingSetting]);

  const handleSaveSmtp = async (event: FormEvent) => {
    event.preventDefault();
    setSaving(true);
    setNotice(null);
    try {
      await saveAdminSMTP({
        smtpHost: host.trim(),
        smtpPort: Number(port) || 465,
        smtpSecure: secure,
        smtpUser: user.trim(),
        smtpFrom: from.trim(),
        ...(pass ? { smtpPass: pass } : {}),
        ...(clearPassword ? { clearPassword: true } : {}),
      });
      setPass('');
      setClearPassword(false);
      setNotice({ ok: true, text: 'SMTP 发信参数已加密保存，注册与重置密码验证码将按此链路真实投递' });
      await onRefresh();
    } catch (err: unknown) {
      setNotice({ ok: false, text: err instanceof Error ? err.message : '保存 SMTP 配置失败' });
    } finally {
      setSaving(false);
    }
  };

  const handleSendTest = async (event: FormEvent) => {
    event.preventDefault();
    if (!testTo.trim()) return;
    setTesting(true);
    setNotice(null);
    try {
      const res = await testAdminSMTP(testTo.trim());
      setNotice({ ok: true, text: res.message || `测试邮件已投递至 ${testTo.trim()}` });
    } catch (err: unknown) {
      setNotice({ ok: false, text: err instanceof Error ? err.message : '测试邮件发送失败' });
    } finally {
      setTesting(false);
    }
  };

  const handleToggleEmailCode = async () => {
    const nextValue = !(authPolicy?.requireEmailCodeOnRegister ?? false);
    setSavingPolicy(true);
    setNotice(null);
    try {
      const updated = await saveAdminAuthPolicy({ requireEmailCodeOnRegister: nextValue });
      setNotice({
        ok: true,
        text: updated.requireEmailCodeOnRegister
          ? '已开启“注册强制邮箱验证码”：新用户注册需通过 SMTP 接收 6 位验证码'
          : '已切换为“免邮箱验证码直接注册”：新用户仅需邮箱和密码即可直接注册',
      });
      await onRefresh();
    } catch (err: unknown) {
      setNotice({ ok: false, text: err instanceof Error ? err.message : '更新注册策略失败' });
    } finally {
      setSavingPolicy(false);
    }
  };

  const handleTogglePublicRegister = async () => {
    const nextValue = !(authPolicy?.allowPublicRegister ?? false);
    setSavingPolicy(true);
    setNotice(null);
    try {
      const updated = await saveAdminAuthPolicy({ allowPublicRegister: nextValue });
      setNotice({
        ok: true,
        text: updated.allowPublicRegister
          ? '已开启“公众自助注册（C 端开放）”：外部创作者可在门户注册并仅使用云图创作能力'
          : '已关闭“公众自助注册”：当前仅限内部员工与授权合作供应商凭账号登录',
      });
      await onRefresh();
    } catch (err: unknown) {
      setNotice({ ok: false, text: err instanceof Error ? err.message : '更新开放注册开关失败' });
    } finally {
      setSavingPolicy(false);
    }
  };

  const handleSaveGlobalPricing = async (event: FormEvent) => {
    event.preventDefault();
    setSavingGlobal(true);
    setNotice(null);
    try {
      await updatePricingSetting({
        pointsPerYuan: Number(pointsPerYuan) || 10,
        usdToCnyRate: Number(usdToCnyRate) || 7.25,
        minMarginBp: Math.round((Number(minMarginPct) || 30) * 100),
        strategy,
        costAveragingMode: pricingSetting?.costAveragingMode,
        lowBalanceCents: Math.round((Number(lowBalanceYuan) || 20) * 100),
      });
      setNotice({ ok: true, text: '全局积分换算、汇率与防亏损毛利红线已保存生效' });
      await onRefresh();
    } catch (err: unknown) {
      setNotice({ ok: false, text: err instanceof Error ? err.message : '保存全局计费基准失败' });
    } finally {
      setSavingGlobal(false);
    }
  };

  const emailCodeEnabled = authPolicy?.requireEmailCodeOnRegister ?? false;
  const publicRegisterEnabled = authPolicy?.allowPublicRegister ?? false;
  const smtpReady = Boolean(smtp?.smtpHost && smtp?.hasPassword);
  const parsedPoints = Math.max(1, Number(pointsPerYuan) || 10);
  const parsedRate = Math.max(0.1, Number(usdToCnyRate) || 7.25);
  const parsedMargin = Math.max(0, Math.min(99, Number(minMarginPct) || 30));
  const parsedLowBalance = Math.max(0, Number(lowBalanceYuan) || 20);

  return {
    notice, setNotice, section, emailCodeEnabled, publicRegisterEnabled, smtpReady, onChangeSection, authPolicy,
    savingPolicy, handleToggleEmailCode, handleTogglePublicRegister, smtp, handleSaveSmtp, host, setHost, port,
    setPort, setSecure, secure, user, setUser, pass, setPass,
    from, setFrom, clearPassword, setClearPassword, saving, handleSendTest, testTo,
    setTestTo, testing, strategy, handleSaveGlobalPricing, pointsPerYuan, setPointsPerYuan, usdToCnyRate,
    setUsdToCnyRate, minMarginPct, setMinMarginPct, lowBalanceYuan, setLowBalanceYuan, setStrategy, savingGlobal,
    parsedPoints, parsedRate, parsedMargin, parsedLowBalance, admin, onLogout,
  };
}
