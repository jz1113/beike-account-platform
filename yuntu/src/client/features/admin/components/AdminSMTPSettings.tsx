import { Save, Send } from 'lucide-react';
import { ADMIN_BTN_PRIMARY, ADMIN_BTN_SECONDARY, ADMIN_CARD_CLASS, ADMIN_INPUT_CLASS, AdminBadge, AdminSelect } from './adminUi';
import { useAdminSettings } from "./useAdminSettings";

type renderAdminSMTPSettingsProps = Pick<ReturnType<typeof useAdminSettings>,
  "smtp" | "handleSaveSmtp" | "host" | "setHost" | "port" | "setPort" | "setSecure" |
  "secure" | "user" | "setUser" | "pass" | "setPass" | "from" | "setFrom" |
  "clearPassword" | "setClearPassword" | "saving" | "handleSendTest" | "testTo" | "setTestTo" | "testing"
> & {
  SMTP_SECURE_OPTIONS: readonly [{ readonly value: "ssl"; readonly label: "465 隐式 SSL/TLS"; }, { readonly value: "starttls"; readonly label: "587 STARTTLS"; }, { readonly value: "none"; readonly label: "不加密 (仅内网)"; }];
};

export function renderAdminSMTPSettings({
  smtp, handleSaveSmtp, host, setHost, port, setPort, setSecure,
  secure, user, setUser, pass, setPass, from, setFrom,
  clearPassword, setClearPassword, saving, handleSendTest, testTo, setTestTo, testing,
  SMTP_SECURE_OPTIONS,
}: renderAdminSMTPSettingsProps) {
  return (
    <div className="grid grid-cols-1 xl:grid-cols-12 gap-5 items-start">
      <section className={`${ADMIN_CARD_CLASS} xl:col-span-7 p-6 space-y-5`}>
        <div className="border-b border-zinc-200/80 pb-4 flex items-center justify-between gap-3">
          <div>
            <h2 className="text-[15px] font-semibold text-zinc-950">SMTP 邮箱验证码发信</h2>
            <p className="text-xs text-zinc-500 mt-1">
              配置用于投递注册与密码重置验证码的邮件服务器（来源：{smtp?.source || 'unconfigured'}）
            </p>
          </div>
          <AdminBadge tone={smtp?.hasPassword ? 'success' : 'warning'}>
            {smtp?.hasPassword ? '密码已配置' : '待配密码'}
          </AdminBadge>
        </div>

        <form onSubmit={handleSaveSmtp} autoComplete="off" className="space-y-4">
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-4 text-xs">
            <label className="space-y-1.5 sm:col-span-2">
              <span className="font-medium text-zinc-900">SMTP 服务器地址 *</span>
              <input
                required
                value={host}
                onChange={(e) => setHost(e.target.value)}
                placeholder="例如：smtp.qq.com"
                className={`${ADMIN_INPUT_CLASS} font-mono`}
              />
            </label>
            <label className="space-y-1.5">
              <span className="font-medium text-zinc-900">端口 *</span>
              <input
                type="number"
                required
                value={port}
                onChange={(e) => {
                  const v = e.target.value;
                  setPort(v);
                  if (v === '465') setSecure('ssl');
                  else if (v === '587') setSecure('starttls');
                }}
                className={`${ADMIN_INPUT_CLASS} tabular-nums`}
              />
            </label>
            <div className="space-y-1.5">
              <span className="block font-medium text-zinc-900">TLS 加密方式</span>
              <AdminSelect
                value={secure}
                options={SMTP_SECURE_OPTIONS}
                onChange={setSecure}
                className="w-full"
                ariaLabel="TLS 加密方式"
              />
            </div>
            <label className="space-y-1.5">
              <span className="font-medium text-zinc-900">发信账号</span>
              <input
                name="smtp_auth_user"
                autoComplete="off"
                value={user}
                onChange={(e) => setUser(e.target.value)}
                placeholder="noreply@yourdomain.com"
                className={ADMIN_INPUT_CLASS}
              />
            </label>
            <label className="space-y-1.5">
              <span className="font-medium text-zinc-900">授权码 / 密码</span>
              <input
                type="password"
                name="smtp_auth_secret"
                autoComplete="new-password"
                value={pass}
                onChange={(e) => setPass(e.target.value)}
                placeholder={smtp?.hasPassword ? '已加密保存，留空不变' : '填写 SMTP 授权码'}
                className={ADMIN_INPUT_CLASS}
              />
            </label>
            <label className="space-y-1.5">
              <span className="font-medium text-zinc-900">发件人显示邮箱</span>
              <input
                value={from}
                onChange={(e) => setFrom(e.target.value)}
                placeholder="留空默认使用发信账号"
                className={ADMIN_INPUT_CLASS}
              />
            </label>
            <label className="flex items-center gap-2 sm:pt-6 text-zinc-700 select-none cursor-pointer">
              <input
                type="checkbox"
                checked={clearPassword}
                onChange={(e) => setClearPassword(e.target.checked)}
                className="rounded border-zinc-300 accent-zinc-900"
              />
              <span>清空已保存密码</span>
            </label>
          </div>

          <div className="pt-2 border-t border-zinc-100 flex justify-end">
            <button type="submit" disabled={saving} className={ADMIN_BTN_PRIMARY}>
              <Save className="w-3.5 h-3.5" />
              <span>{saving ? '保存中…' : '保存 SMTP 配置'}</span>
            </button>
          </div>
        </form>
      </section>

      <section className={`${ADMIN_CARD_CLASS} xl:col-span-5 p-6 space-y-4`}>
        <div className="border-b border-zinc-200/80 pb-4">
          <h3 className="text-[15px] font-semibold text-zinc-950">连通性测试</h3>
          <p className="text-xs text-zinc-500 mt-1">
            保存参数后向指定邮箱发送真实测试邮件，验证端口、授权码与 TLS 握手是否畅通。
          </p>
        </div>

        <form onSubmit={handleSendTest} autoComplete="off" className="space-y-3 text-xs">
          <label className="block space-y-1.5">
            <span className="font-medium text-zinc-900">测试收件邮箱</span>
            <input
              type="email"
              required
              value={testTo}
              onChange={(e) => setTestTo(e.target.value)}
              placeholder="输入收件邮箱，例如 123456@qq.com"
              className={ADMIN_INPUT_CLASS}
            />
          </label>
          <button type="submit" disabled={testing} className={`${ADMIN_BTN_SECONDARY} w-full`}>
            <Send className="w-3.5 h-3.5" />
            <span>{testing ? '投递中…' : '发送测试邮件'}</span>
          </button>
        </form>

        <div className="rounded-lg border border-zinc-200/80 bg-zinc-50/70 p-3.5 space-y-1.5 text-[11px] text-zinc-600 leading-relaxed">
          <div className="font-medium text-zinc-800">常见端口对照建议</div>
          <div>• QQ / 163 / 企业微信邮箱：优先使用 `465 + 隐式 SSL/TLS` 与专用授权码。</div>
          <div>• 海外邮件中继（Resend / Postmark / SES）：常用 `587 + STARTTLS`。</div>
        </div>
      </section>
    </div>
  );
}
