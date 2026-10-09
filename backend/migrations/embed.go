// Package migrations 内嵌按版本号排序的 SQL 迁移文件。
//
// 新增结构变更时，追加 NNNN_说明.sql 即可；已执行的文件不得再修改。
// 0001 为历史基线（幂等 DDL），之后的文件只会执行一次。
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
