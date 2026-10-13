// 台账回填命令。先加 -dry-run 核对数字，确认后再去掉该参数正式写入。
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"beike/internal/backfill"
	"beike/internal/platform"
)

func main() {
	file := flag.String("file", "", "台账 xlsx 路径")
	org := flag.Int64("org", 0, "供应商机构 ID")
	actor := flag.Int64("actor", 0, "提报用户 ID，须属于该机构")
	dry := flag.Bool("dry-run", false, "完整执行后回滚，只输出对账")
	manifest := flag.String("manifest", "", "对账清单 JSON 的输出路径")
	layout := flag.String("layout", "", "留空为单表台账；summary 为思佰尔汇总表；yuan 为予安四工作表；sibaier-dy 为思佰尔抖音账号提报表")
	flag.Parse()
	if *file == "" || *org <= 0 || *actor <= 0 {
		fmt.Fprintln(os.Stderr, "用法: beike-backfill -file 台账.xlsx -org 机构ID -actor 用户ID [-layout summary|yuan|sibaier-dy] [-dry-run] [-manifest 清单.json]")
		os.Exit(2)
	}
	if os.Getenv("DATABASE_URL") == "" || os.Getenv("DATA_DIR") == "" {
		fmt.Fprintln(os.Stderr, "需要 DATABASE_URL 和 DATA_DIR")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := platform.OpenPool(ctx, os.Getenv("DATABASE_URL")); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer platform.DB.Close()
	report, err := backfill.Run(ctx, backfill.Options{
		File: *file, OrgID: *org, ActorID: *actor, DryRun: *dry, DataDir: os.Getenv("DATA_DIR"), Layout: *layout,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Print(report.Text())
	if *manifest == "" {
		return
	}
	body, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err = os.WriteFile(*manifest, append(body, '\n'), 0600); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("清单已写入", *manifest)
}
