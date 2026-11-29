package auth

import (
	"bytes"
	"context"
	"crypto/tls"
	"database/sql"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/config"
	dbauth "beike.local/cloud/src/backend/internal/platform/database/auth"
)

// SMTPConfig 描述用于发送邮件的 SMTP 连接与认证配置。
type SMTPConfig struct {
	Host      string `json:"smtpHost"`
	Port      int    `json:"smtpPort"`
	Secure    string `json:"smtpSecure"` // ssl | starttls | none
	User      string `json:"smtpUser"`
	Pass      string `json:"-"`
	From      string `json:"smtpFrom"`
	HasPass   bool   `json:"hasPassword"`
	Source    string `json:"source"` // database | env | unconfigured
	tlsConfig *tls.Config
}

// EmailMessage 描述待发送的邮件内容。
type EmailMessage struct {
	To      string
	Subject string
	HTML    string
}

// Mailer 定义发信能力抽象，默认使用原生 SMTP 客户端。
type Mailer interface {
	Send(ctx context.Context, smtpCfg SMTPConfig, msg EmailMessage) error
}

type smtpMailer struct{}

var defaultMailer Mailer = smtpMailer{}

// LoadSMTPConfig 优先从数据库读取持久化 SMTP 配置，未配置时回退至环境变量。
func LoadSMTPConfig(ctx context.Context, db *sql.DB, cfg config.Config) (SMTPConfig, error) {
	var settings dbauth.SMTPSettings
	if db != nil {
		value, err := dbauth.ReadSMTPSettings(ctx, db)
		if err != nil {
			return SMTPConfig{}, fmt.Errorf("读取数据库 SMTP 配置失败: %w", err)
		}
		settings = value
	}
	host := strings.TrimSpace(settings.Host)
	if host != "" {
		port := settings.Port
		pass := ""
		if strings.TrimSpace(settings.Password) != "" {
			decrypted, err := DecryptCredential(cfg, settings.Password)
			if err != nil {
				return SMTPConfig{}, err
			}
			pass = decrypted
		}
		if port <= 0 || port > 65535 {
			port = 465
		}
		secure := normalizeSMTPSecure(settings.Secure, port)
		user := strings.TrimSpace(settings.User)
		from := strings.TrimSpace(settings.From)
		if from == "" && user != "" {
			from = user
		}
		return SMTPConfig{
			Host:    host,
			Port:    port,
			Secure:  secure,
			User:    user,
			Pass:    pass,
			From:    from,
			HasPass: pass != "",
			Source:  "database",
		}, nil
	}

	if strings.TrimSpace(cfg.SMTPHost) != "" {
		envPort := cfg.SMTPPort
		if envPort <= 0 || envPort > 65535 {
			envPort = 465
		}
		envUser := strings.TrimSpace(cfg.SMTPUser)
		envFrom := strings.TrimSpace(cfg.SMTPFrom)
		if envFrom == "" {
			envFrom = envUser
		}
		return SMTPConfig{
			Host:    strings.TrimSpace(cfg.SMTPHost),
			Port:    envPort,
			Secure:  normalizeSMTPSecure(cfg.SMTPSecure, envPort),
			User:    envUser,
			Pass:    cfg.SMTPPass,
			From:    envFrom,
			HasPass: cfg.SMTPPass != "",
			Source:  "env",
		}, nil
	}

	return SMTPConfig{
		Port:   465,
		Secure: "ssl",
		Source: "unconfigured",
	}, nil
}

func normalizeSMTPSecure(raw string, port int) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "ssl", "tls", "smtps":
		return "ssl"
	case "starttls":
		return "starttls"
	case "none", "plain":
		return "none"
	default:
		if port == 587 {
			return "starttls"
		}
		return "ssl"
	}
}

func (s smtpMailer) Send(ctx context.Context, smtpCfg SMTPConfig, msg EmailMessage) error {
	return SendSMTP(ctx, smtpCfg, msg)
}

// SendSMTP 通过原生 SMTP（支持 465 隐式 SSL 与 587 STARTTLS）发送邮件。
func SendSMTP(ctx context.Context, smtpCfg SMTPConfig, msg EmailMessage) error {
	if strings.TrimSpace(smtpCfg.Host) == "" {
		return errors.New("未配置 SMTP 服务器地址，请先在后台系统设置或环境变量中配置发信参数")
	}
	port := smtpCfg.Port
	if port <= 0 || port > 65535 {
		port = 465
	}
	secure := normalizeSMTPSecure(smtpCfg.Secure, port)

	fromHeader := strings.TrimSpace(smtpCfg.From)
	if fromHeader == "" {
		fromHeader = strings.TrimSpace(smtpCfg.User)
	}
	if fromHeader == "" {
		return errors.New("未配置发件人邮箱（SMTP_FROM / SMTP_USER）")
	}
	envelopeFrom, err := parseBareAddress(fromHeader)
	if err != nil {
		return fmt.Errorf("发件人地址无效: %w", err)
	}
	envelopeTo, err := parseBareAddress(msg.To)
	if err != nil {
		return fmt.Errorf("收件人地址无效: %w", err)
	}

	dialCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	addr := net.JoinHostPort(smtpCfg.Host, strconv.Itoa(port))
	tlsCfg := &tls.Config{
		ServerName: smtpCfg.Host,
		MinVersion: tls.VersionTLS12,
	}
	if smtpCfg.tlsConfig != nil {
		tlsCfg = smtpCfg.tlsConfig.Clone()
		if tlsCfg.ServerName == "" {
			tlsCfg.ServerName = smtpCfg.Host
		}
	}

	var conn net.Conn
	if secure == "ssl" {
		dialer := &tls.Dialer{
			NetDialer: &net.Dialer{Timeout: 12 * time.Second},
			Config:    tlsCfg,
		}
		conn, err = dialer.DialContext(dialCtx, "tcp", addr)
	} else {
		var netDialer net.Dialer
		conn, err = netDialer.DialContext(dialCtx, "tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("连接 SMTP 服务器失败: %w", err)
	}
	if deadline, ok := dialCtx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}

	client, err := smtp.NewClient(conn, smtpCfg.Host)
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("初始化 SMTP 客户端失败: %w", err)
	}
	defer func() {
		_ = client.Close()
	}()

	if secure == "starttls" {
		ok, _ := client.Extension("STARTTLS")
		if !ok {
			return errors.New("SMTP 服务器不支持 STARTTLS 加密")
		}
		if err := client.StartTLS(tlsCfg); err != nil {
			return fmt.Errorf("SMTP STARTTLS 握手失败: %w", err)
		}
	}

	if strings.TrimSpace(smtpCfg.User) != "" || smtpCfg.Pass != "" {
		ok, authMechs := client.Extension("AUTH")
		if !ok {
			return errors.New("SMTP 服务器未声明 AUTH 扩展，无法完成账号密码认证")
		}
		var authMethod smtp.Auth
		if strings.Contains(authMechs, "PLAIN") {
			authMethod = smtp.PlainAuth("", smtpCfg.User, smtpCfg.Pass, smtpCfg.Host)
		} else if strings.Contains(authMechs, "LOGIN") {
			authMethod = &loginAuth{username: smtpCfg.User, password: smtpCfg.Pass}
		} else {
			authMethod = smtp.PlainAuth("", smtpCfg.User, smtpCfg.Pass, smtpCfg.Host)
		}
		if err := client.Auth(authMethod); err != nil {
			return fmt.Errorf("SMTP 身份认证失败: %w", err)
		}
	}

	if err := client.Mail(envelopeFrom); err != nil {
		return fmt.Errorf("SMTP MAIL FROM 失败: %w", err)
	}
	if err := client.Rcpt(envelopeTo); err != nil {
		return fmt.Errorf("SMTP RCPT TO 失败: %w", err)
	}
	writer, err := client.Data()
	if err != nil {
		return fmt.Errorf("SMTP DATA 请求失败: %w", err)
	}

	rawMIME := buildMIMEMessage(fromHeader, envelopeTo, msg.Subject, msg.HTML)
	if _, err := writer.Write(rawMIME); err != nil {
		_ = writer.Close()
		return fmt.Errorf("写入邮件正文失败: %w", err)
	}
	if err := writer.Close(); err != nil {
		return fmt.Errorf("提交邮件内容失败: %w", err)
	}
	if err := client.Quit(); err != nil {
		return fmt.Errorf("关闭 SMTP 会话失败: %w", err)
	}
	return nil
}

func parseBareAddress(raw string) (string, error) {
	addr, err := mail.ParseAddress(strings.TrimSpace(raw))
	if err != nil || strings.TrimSpace(addr.Address) == "" {
		return "", errors.New("邮箱地址格式非法")
	}
	return addr.Address, nil
}

func buildMIMEMessage(fromHeader, toAddr, subject, htmlBody string) []byte {
	var buf bytes.Buffer
	encodedSubject := mime.QEncoding.Encode("utf-8", subject)
	msgID, _ := NewID("msg")
	buf.WriteString("From: " + sanitizeHeader(fromHeader) + "\r\n")
	buf.WriteString("To: " + sanitizeHeader(toAddr) + "\r\n")
	buf.WriteString("Subject: " + encodedSubject + "\r\n")
	buf.WriteString("Date: " + time.Now().UTC().Format(time.RFC1123Z) + "\r\n")
	buf.WriteString("Message-ID: <" + msgID + "@beike.local>\r\n")
	buf.WriteString("MIME-Version: 1.0\r\n")
	buf.WriteString("Content-Type: text/html; charset=UTF-8\r\n")
	buf.WriteString("\r\n")
	buf.WriteString(htmlBody)
	return buf.Bytes()
}

func sanitizeHeader(value string) string {
	return strings.NewReplacer("\r", "", "\n", "").Replace(strings.TrimSpace(value))
}

// BuildVerificationCodeEmail 构造注册/登录/重置密码邮箱验证码的简体中文 HTML 邮件。
func BuildVerificationCodeEmail(purpose, code string) (subject string, html string) {
	actionLabel := "账号登录"
	switch purpose {
	case "register":
		actionLabel = "新账号注册"
	case "reset":
		actionLabel = "密码重置"
	}
	subject = fmt.Sprintf("【贝壳AGI】您的%s验证码：%s", actionLabel, code)
	html = fmt.Sprintf(`<!DOCTYPE html>
<html lang="zh-CN">
<body style="font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,sans-serif;background:#0a0a0a;color:#f5f5f5;padding:32px 16px;">
  <div style="max-width:520px;margin:0 auto;background:#141414;border:1px solid #262626;border-radius:12px;padding:28px;">
    <h2 style="margin:0 0 12px;font-size:18px;color:#ffffff;">贝壳AGI · %s验证</h2>
    <p style="margin:0 0 20px;font-size:14px;line-height:1.6;color:#a3a3a3;">
      您正在进行<strong>%s</strong>操作。请在 10 分钟内输入以下 6 位数字验证码（最多允许核验 5 次）：
    </p>
    <div style="background:#0a0a0a;border:1px solid #333333;border-radius:8px;padding:16px;text-align:center;font-size:30px;font-weight:700;letter-spacing:8px;color:#ffffff;">
      %s
    </div>
    <p style="margin:20px 0 0;font-size:12px;line-height:1.5;color:#737373;">
      如非本人操作，请忽略此邮件。请勿将验证码转发或泄露给他人。
    </p>
  </div>
</body>
</html>`, actionLabel, actionLabel, code)
	return subject, html
}

type loginAuth struct {
	username string
	password string
}

func (a *loginAuth) Start(_ *smtp.ServerInfo) (string, []byte, error) {
	return "LOGIN", nil, nil
}

func (a *loginAuth) Next(fromServer []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	prompt := strings.ToLower(string(fromServer))
	if strings.Contains(prompt, "username") {
		return []byte(a.username), nil
	}
	if strings.Contains(prompt, "password") {
		return []byte(a.password), nil
	}
	return nil, errors.New("未知的 SMTP LOGIN 质询提示")
}
