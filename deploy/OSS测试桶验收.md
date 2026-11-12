# 真实 OSS 测试桶验收

在能访问两个测试桶的 Linux amd64 测试机解压候选发布包，进入包含 `beike-platform` 和 `deploy/` 的目录。使用普通系统用户，准备 Python 3.9+ 和 PostgreSQL 14 工具（含 `initdb`、`pg_ctl`、`psql`、`createdb`、`pg_dump`、`pg_restore` 及服务端 `pg_trgm` 扩展）。验收自行启动仅监听本机的临时 PG14 和应用，创建合成账号、两张合成 PNG 和两套临时数据库。只需提供测试桶及测试凭据。

## 准备两个测试桶

- 在同一地域建两个独立的私有标准存储桶，一个作源桶，一个作恢复桶。使用专用空桶，名称中带独立的 `qa` 或 `test` 字段。两个桶的数据读写范围都限定在 `quark/*`。
- 恢复桶使用从未启用过版本控制的桶。启用过或暂停版本控制时，OSS 的禁止覆盖请求头不起作用。应用为每份截图内容生成独立对象键，历史版本用普通 GetObject 回读。[阿里云 PutObject 文档](https://www.alibabacloud.com/help/en/oss/developer-reference/putobject)
- 建议用同地域测试 ECS 访问内网 endpoint，例如 `oss-cn-hangzhou-internal.aliyuncs.com`。若账户允许通过默认公网域名访问数据，也可使用 `oss-cn-hangzhou.aliyuncs.com`。当前验收入口支持这两种地域域名。配置 `region` 使用 `cn-hangzhou` 形式。服务和备份会用阿里云 SDK 的 V4 签名器，新建桶需要兼容 V4。[阿里云签名迁移说明](https://help.aliyun.com/zh/oss/developer-reference/guidelines-for-upgrading-v1-signatures-to-v4-signatures/)
- 此次最小权限配置适用于无 KMS 加密或 OSS 托管加密的桶。若指定 SSE-KMS，需另外核对写入对密钥的 GenerateDataKey/Decrypt 和读取对密钥的 Decrypt 授权。[上传权限](https://www.alibabacloud.com/help/en/oss/developer-reference/put-object) · [读取权限](https://www.alibabacloud.com/help/en/oss/developer-reference/getobject)

## 配置三个独立身份

1. 应用上传账号仅对 **源桶** 的 `quark/*` 授予 `oss:PutObject` 和 `oss:GetObject`，用于应用上传、读取当前截图。
2. 备份账号仅对 **源桶** 的 `quark/*` 授予 `oss:GetObject`，用于正式备份读取清单引用的当前和历史文件。
3. 恢复账号仅对 **恢复桶** 的 `quark/*` 授予 `oss:GetObject` 和 `oss:PutObject`，用于写前检查、条件写入和恢复后读回。

桶由云管理员提前建好。上面三个身份均无需列桶、列对象、删除对象、读取原生 versionId、改 ACL 或管理桶。请将生成的三份策略分别绑定到各自的 RAM 用户或角色，并检查已有策略及 bucket policy 是否额外授权或显式拒绝。脚本按对象键访问，不需要通过 OSS 控制台浏览目录。[阿里云 RAM 资源范围说明](https://www.alibabacloud.com/help/en/oss/user-guide/access-control-base-on-ram-policy)

```sh
cp deploy/oss-acceptance.example.json ./oss-qa.json
# 编辑 source_bucket、restore_bucket、region、endpoint 后生成三份 RAM 策略
python3 deploy/oss_acceptance.py --config ./oss-qa.json --plan
```

用测试机的秘密管理工具向启动进程注入以下环境变量。三组凭据应对应三个不同身份，使用 STS 时令牌有效期须覆盖整轮验收。

- 上传：`BEIKE_QA_UPLOAD_ACCESS_KEY_ID`、`BEIKE_QA_UPLOAD_ACCESS_KEY_SECRET`，STS 另设 `BEIKE_QA_UPLOAD_SECURITY_TOKEN`。
- 备份：`BEIKE_QA_BACKUP_ACCESS_KEY_ID`、`BEIKE_QA_BACKUP_ACCESS_KEY_SECRET`，STS 另设 `BEIKE_QA_BACKUP_SECURITY_TOKEN`。
- 恢复：`BEIKE_QA_RESTORE_ACCESS_KEY_ID`、`BEIKE_QA_RESTORE_ACCESS_KEY_SECRET`，STS 另设 `BEIKE_QA_RESTORE_SECURITY_TOKEN`。

## 执行与判定

```sh
# Ubuntu 使用版本目录，确保 initdb 和 pg_restore 等工具均为 PG14
export PATH="/usr/lib/postgresql/14/bin:$PATH"
python3 deploy/oss_acceptance.py --config ./oss-qa.json --run --output ./oss-qa-results
```

脚本先通过候选应用上传两版同名截图，使用备份身份运行 `backup.sh`，检查两份文件的 SHA-256。接着检查恢复桶尚无本轮的对象键，使用恢复身份运行 `backup.py restore`。最后逐键回读并校验两版文件，从恢复库重新以高级管理员登录，检查历史事件和当前截图。

以命令退出码 0 和 `oss-qa-results/oss-acceptance-*/result.json` 的 `status: PASS` 为通过依据。报告含测试目标、对象键、摘要和失败阶段；同目录保留合成备份和本地应用日志。一次成功验收通常会在每个桶各写入两张小图，重复验收使用新的随机名称。脚本结束后停止本地服务并清理临时数据库。对象保留供复核，云管理员可对两个专用桶的 `quark/` 前缀设置生命周期过期。

若失败，先看报告的 `step`。上传阶段检查源桶地域、网络及上传身份；备份阶段检查备份账号读源对象的权限；目标检查或恢复阶段检查恢复桶域名及 GetObject/PutObject 权限。读一个尚不存在的目标测试键应返回 HTTP 404，403 作为权限或访问失败处理。确认问题后重新执行同一条命令即可。
