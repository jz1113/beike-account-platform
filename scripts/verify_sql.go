//go:build ignore

package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/jackc/pgx/v5"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: verify_sql.go <sql>")
		os.Exit(2)
	}
	sql := os.Args[1]
	ctx := context.Background()
	dsn := os.Getenv("OWNER_DATABASE_URL")
	if dsn == "" {
		dsn = os.Getenv("DATABASE_URL")
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		panic(err)
	}
	defer conn.Close(ctx)
	if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(sql)), "SELECT") {
		var value any
		if err := conn.QueryRow(ctx, sql).Scan(&value); err != nil {
			panic(err)
		}
		fmt.Print(value)
		return
	}
	if _, err := conn.Exec(ctx, sql); err != nil {
		panic(err)
	}
}
