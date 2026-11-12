package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"beike/internal/platform"
	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"
)

// Recover an unactivated administrator when nobody can sign in to issue a reset.
// The database owner runs this offline command on the intended instance.
func reissueAdminActivation(args []string) error {
	flags := flag.NewFlagSet("reissue-admin-activation", flag.ContinueOnError)
	username := flags.String("username", "", "现有高级管理员账号")
	output := flags.String("output", "", "新的私密凭据文件路径")
	if err := flags.Parse(args); err != nil {
		return err
	}
	dsn := os.Getenv("OWNER_DATABASE_URL")
	if dsn == "" || *username == "" || *output == "" || flags.NArg() != 0 {
		return errors.New("需设置 OWNER_DATABASE_URL 并指定 --username 和 --output")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return errors.New("无法连接指定的数据库")
	}
	defer conn.Close(ctx)
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var id int64
	var hash string
	var pending bool
	err = tx.QueryRow(ctx, `SELECT u.id,u.password_hash,u.must_change_password FROM users u JOIN organizations o ON o.id=u.org_id
		WHERE u.username=$1 AND u.active AND o.active AND u.role='SUPER_ADMIN' FOR UPDATE OF u,o`, *username).Scan(&id, &hash, &pending)
	if err != nil {
		return fmt.Errorf("无法锁定启用的高级管理员：%w", err)
	}
	if !pending && bcrypt.CompareHashAndPassword([]byte(hash), []byte("123456")) != nil {
		return errors.New("账号已激活，保留现有凭据")
	}
	token := platform.Token()[:24]
	newHash, err := bcrypt.GenerateFromPassword([]byte(token), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE users SET password_hash=$1,must_change_password=true,activation_expires_at=now()+interval '7 days' WHERE id=$2`, newHash, id); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM sessions WHERE user_id=$1`, id); err != nil {
		return err
	}

	file, err := os.OpenFile(*output, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(file, token)
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err = errors.Join(err, closeErr); err != nil {
		os.Remove(*output)
		return err
	}
	// Preserve the private file on an ambiguous commit outcome. Reissuing with a
	// new path is safe while the account still requires activation.
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("提交结果未确认，请核实账号状态：%w", err)
	}
	fmt.Fprintf(os.Stderr, "已为高级管理员 %s（ID %d）重新签发激活凭据，有效期 7 天。\n", *username, id)
	return nil
}
