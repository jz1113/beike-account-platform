package auth

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"math/big"
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database"
	"beike.local/cloud/src/backend/internal/platform/database/migrate"
)

func selfSignedTLSConfig(t *testing.T) *tls.Config {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:     []string{"localhost"},
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	keyBytes, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyBytes})
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	return &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
	}
}

type recordedSMTP struct {
	authUsed string
	mailFrom string
	rcptTo   string
	data     string
	upgraded bool
}

func startFakeSMTPServer(t *testing.T, mode string, serverTLS *tls.Config) (int, <-chan recordedSMTP) {
	t.Helper()
	var ln net.Listener
	var err error
	if mode == "ssl" {
		ln, err = tls.Listen("tcp", "127.0.0.1:0", serverTLS)
	} else {
		ln, err = net.Listen("tcp", "127.0.0.1:0")
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	out := make(chan recordedSMTP, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()

		var rec recordedSMTP
		reader := bufio.NewReader(conn)
		writeLine := func(line string) {
			_, _ = conn.Write([]byte(line + "\r\n"))
		}
		writeLine("220 smtp.beike.local ESMTP ready")

		inData := false
		var bodyBuf strings.Builder
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				break
			}
			trimmed := strings.TrimRight(line, "\r\n")
			if inData {
				if trimmed == "." {
					inData = false
					rec.data = bodyBuf.String()
					writeLine("250 2.0.0 Ok queued")
					continue
				}
				bodyBuf.WriteString(trimmed + "\n")
				continue
			}

			upper := strings.ToUpper(trimmed)
			switch {
			case strings.HasPrefix(upper, "EHLO") || strings.HasPrefix(upper, "HELO"):
				writeLine("250-smtp.beike.local")
				if mode == "starttls" && !rec.upgraded {
					writeLine("250-STARTTLS")
				}
				if mode == "ssl" {
					writeLine("250 AUTH PLAIN")
				} else {
					writeLine("250 AUTH LOGIN")
				}
			case upper == "STARTTLS" && mode == "starttls":
				writeLine("220 Ready to start TLS")
				tlsConn := tls.Server(conn, serverTLS)
				if err := tlsConn.Handshake(); err != nil {
					return
				}
				conn = tlsConn
				reader = bufio.NewReader(conn)
				rec.upgraded = true
			case strings.HasPrefix(upper, "AUTH PLAIN"):
				rec.authUsed = "PLAIN:" + strings.TrimSpace(trimmed[len("AUTH PLAIN"):])
				writeLine("235 2.7.0 Authentication successful")
			case upper == "AUTH LOGIN":
				rec.authUsed = "LOGIN"
				writeLine("334 " + base64.StdEncoding.EncodeToString([]byte("Username:")))
				u, _ := reader.ReadString('\n')
				writeLine("334 " + base64.StdEncoding.EncodeToString([]byte("Password:")))
				p, _ := reader.ReadString('\n')
				rec.authUsed += ":" + strings.TrimSpace(u) + "/" + strings.TrimSpace(p)
				writeLine("235 2.7.0 Authentication successful")
			case strings.HasPrefix(upper, "MAIL FROM:"):
				rec.mailFrom = trimmed
				writeLine("250 Ok")
			case strings.HasPrefix(upper, "RCPT TO:"):
				rec.rcptTo = trimmed
				writeLine("250 Ok")
			case upper == "DATA":
				inData = true
				writeLine("354 End data with <CR><LF>.<CR><LF>")
			case upper == "QUIT":
				writeLine("221 Bye")
				out <- rec
				return
			default:
				writeLine("250 Ok")
			}
		}
		out <- rec
	}()

	_, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port, _ := strconv.Atoi(portStr)
	return port, out
}

func TestSendSMTPImplicitSSLAndStartTLS(t *testing.T) {
	serverTLS := selfSignedTLSConfig(t)
	clientTLS := &tls.Config{InsecureSkipVerify: true}

	t.Run("implicit-ssl-465-style", func(t *testing.T) {
		port, done := startFakeSMTPServer(t, "ssl", serverTLS)
		err := SendSMTP(context.Background(), SMTPConfig{
			Host:      "127.0.0.1",
			Port:      port,
			Secure:    "ssl",
			User:      "noreply@beike.ai",
			Pass:      "smtp-secret-465",
			From:      "贝壳AGI <noreply@beike.ai>",
			tlsConfig: clientTLS,
		}, EmailMessage{
			To:      "creator@qq.com",
			Subject: "【贝壳AGI】注册验证码",
			HTML:    "<p>123456</p>",
		})
		if err != nil {
			t.Fatalf("implicit ssl SendSMTP failed: %v", err)
		}
		rec := <-done
		if !strings.HasPrefix(rec.authUsed, "PLAIN:") {
			t.Fatalf("expected PLAIN auth, got %q", rec.authUsed)
		}
		if !strings.Contains(rec.mailFrom, "noreply@beike.ai") || !strings.Contains(rec.rcptTo, "creator@qq.com") {
			t.Fatalf("unexpected envelope: from=%q to=%q", rec.mailFrom, rec.rcptTo)
		}
		if !strings.Contains(rec.data, "123456") {
			t.Fatalf("expected MIME body to contain code, got %q", rec.data)
		}
	})

	t.Run("starttls-587-style-with-login-auth", func(t *testing.T) {
		port, done := startFakeSMTPServer(t, "starttls", serverTLS)
		err := SendSMTP(context.Background(), SMTPConfig{
			Host:      "127.0.0.1",
			Port:      port,
			Secure:    "starttls",
			User:      "sender@163.com",
			Pass:      "smtp-secret-587",
			From:      "sender@163.com",
			tlsConfig: clientTLS,
		}, EmailMessage{
			To:      "user@163.com",
			Subject: "STARTTLS 测试",
			HTML:    "<p>654321</p>",
		})
		if err != nil {
			t.Fatalf("starttls SendSMTP failed: %v", err)
		}
		rec := <-done
		if !rec.upgraded || !strings.HasPrefix(rec.authUsed, "LOGIN:") {
			t.Fatalf("expected STARTTLS upgrade + LOGIN auth, got upgraded=%v auth=%q", rec.upgraded, rec.authUsed)
		}
		if !strings.Contains(rec.data, "654321") {
			t.Fatalf("expected MIME body to contain code, got %q", rec.data)
		}
	})
}

func TestLoadSMTPConfigPrecedenceAndDecryption(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "smtp.db")
	if err := migrate.Run(dbPath, "", false); err != nil {
		t.Fatal(err)
	}
	db, err := database.OpenRequired(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	cfg := config.Config{
		DatabaseURL:    "file:" + dbPath,
		DatabasePath:   dbPath,
		RelaySecretKey: "relay-test-master-secret-32-bytes",
		SMTPHost:       "smtp.env.example.com",
		SMTPPort:       587,
		SMTPSecure:     "starttls",
		SMTPUser:       "env-user@example.com",
		SMTPPass:       "env-pass",
		SMTPFrom:       "Env Sender <env-user@example.com>",
	}

	got, err := LoadSMTPConfig(context.Background(), db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got.Source != "env" || got.Host != "smtp.env.example.com" || got.Port != 587 || got.Secure != "starttls" {
		t.Fatalf("unexpected env fallback smtp config: %+v", got)
	}

	sealed, err := EncryptSecret(SecretMaterial(cfg), "db-secret-pass")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		UPDATE "PricingSetting"
		SET "smtpHost" = 'smtp.qq.com', "smtpPort" = 465, "smtpSecure" = 'ssl', "smtpUser" = 'admin@qq.com', "smtpPassEncrypted" = ?, "smtpFrom" = '贝壳AGI <admin@qq.com>'
		WHERE "id" = 1
	`, sealed); err != nil {
		t.Fatal(err)
	}

	gotDB, err := LoadSMTPConfig(context.Background(), db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if gotDB.Source != "database" || gotDB.Host != "smtp.qq.com" || gotDB.Pass != "db-secret-pass" || !gotDB.HasPass {
		t.Fatalf("unexpected database smtp config: %+v", gotDB)
	}
}
