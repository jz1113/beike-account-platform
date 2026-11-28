package server

import (
	"fmt"
	"strings"
	"time"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/sign"
)

func maskDocSecret(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "（未配置）"
	}
	if len(s) <= 8 {
		return strings.Repeat("*", len(s))
	}
	return s[:4] + strings.Repeat("*", len(s)-8) + s[len(s)-4:]
}

// BuildPlatformIntegrationDoc 生成美团小说三方供稿拉取接口的标准 Markdown 对接文档（支持完整版与密钥脱敏版）
func BuildPlatformIntegrationDoc(cfg model.PlatformPullConfig, masked bool) (string, string) {
	suffix := ""
	if masked {
		suffix = "_脱敏版"
	}
	filename := fmt.Sprintf("贝壳AIGC_美团小说_三方供稿拉取接口对接文档%s.md", suffix)

	proto := strings.TrimSpace(cfg.Protocol)
	if proto == "" {
		proto = "https"
	}
	host := strings.TrimSpace(cfg.Host)
	baseURL := "https://[待配置公网域名]"
	if host != "" {
		baseURL = fmt.Sprintf("%s://%s", proto, host)
	}

	supplierName := strings.TrimSpace(cfg.SupplierName)
	if supplierName == "" {
		supplierName = "贝壳AIGC内容管理平台"
	}
	supplierCode := strings.TrimSpace(cfg.SupplierCode)
	if supplierCode == "" {
		supplierCode = "（未指定，按主体名称对接）"
	}
	qps := cfg.RateLimitQps
	if qps <= 0 {
		qps = 50
	}
	whitelistDesc := "不限制来源出口 IP（如贵司需加固，可提供出口 IP/CIDR 给我方加入白名单）"
	if strings.TrimSpace(cfg.IPWhitelist) != "" {
		whitelistDesc = "`" + strings.ReplaceAll(strings.TrimSpace(cfg.IPWhitelist), "\n", ", ") + "`"
	}
	dateParamDesc := "无额外强制日期字段"
	if strings.TrimSpace(cfg.RequiredDateParam) != "" {
		dateParamDesc = fmt.Sprintf("必填参数 `%s`（建议格式 `YYYY-MM-DD`，须同时参与 `sign` 签名计算）", strings.TrimSpace(cfg.RequiredDateParam))
	}
	strictDesc := "已开启严格验签（生产标准）"
	if !cfg.StrictSignCheck {
		strictDesc = "调试放行模式（仅用于联调阶段，上线前须开启严格验签）"
	}
	gatewayStatus := "已启用"
	if !cfg.Enabled {
		gatewayStatus = "当前暂停开放（接口将返回 code=503）"
	}

	appSecretVal := strings.TrimSpace(cfg.AppSecret)
	staticKeyVal := strings.TrimSpace(cfg.AppSeverAuthStaticKey)
	if masked {
		appSecretVal = maskDocSecret(appSecretVal)
		staticKeyVal = maskDocSecret(staticKeyVal)
	}

	nowStr := time.Now().Format("2006-01-02 15:04:05")

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("# %s · 三方供稿拉取接口对接文档（美团小说）\n\n", supplierName))
	sb.WriteString(fmt.Sprintf("> **文档版本**：`v1.0` · **生成时间**：`%s (CST)` · **文档安全级别**：%s\n\n",
		nowStr,
		func() string {
			if masked {
				return "`公开脱敏版（密钥已打码，请通过加密私信另行索取完整密钥）`"
			}
			return "`完整交付版（含正式对接密钥，请妥善保管并仅限技术对接群/加密通道传输）`"
		}(),
	))

	// 1. 接入概览与交付凭证
	sb.WriteString("## 1. 接入概览与交付凭证\n\n")
	sb.WriteString("| 配置项 | 当前配置说明 |\n")
	sb.WriteString("| :--- | :--- |\n")
	sb.WriteString(fmt.Sprintf("| **供稿签约主体** | %s |\n", supplierName))
	sb.WriteString(fmt.Sprintf("| **合作方编码 (supplierCode)** | %s |\n", supplierCode))
	sb.WriteString("| **对接业务范围** | 美团小说 (`meituan_novel`) |\n")
	sb.WriteString(fmt.Sprintf("| **网关运行状态** | %s |\n", gatewayStatus))
	sb.WriteString(fmt.Sprintf("| **服务网关 Base URL** | `%s` |\n", baseURL))
	sb.WriteString("| **通信协议与编码** | `HTTPS GET` · `UTF-8` · `application/json` |\n")
	sb.WriteString(fmt.Sprintf("| **验签模式** | %s |\n", strictDesc))
	sb.WriteString(fmt.Sprintf("| **强制日期/时间参数** | %s |\n", dateParamDesc))
	sb.WriteString(fmt.Sprintf("| **IP 白名单策略** | %s |\n", whitelistDesc))
	sb.WriteString(fmt.Sprintf("| **建议超时与并发** | 连接超时 `5s` · 读取超时 `15s` · 建议拉取并发 `≤ %d QPS` |\n", qps))
	if strings.TrimSpace(cfg.ContactNote) != "" {
		sb.WriteString(fmt.Sprintf("| **技术对接备注** | %s |\n", strings.ReplaceAll(strings.TrimSpace(cfg.ContactNote), "\n", " ")))
	}
	sb.WriteString("\n### 1.1 鉴权凭证清单\n\n")
	sb.WriteString("| 凭证字段 | 交付值 | 用途说明 |\n")
	sb.WriteString("| :--- | :--- | :--- |\n")
	sb.WriteString(fmt.Sprintf("| `APP_SECRET` | `%s` | 核心签名密钥（拼接前缀部分） |\n", appSecretVal))
	sb.WriteString(fmt.Sprintf("| `appSeverAuthStaticKey` | `%s` | 美团侧静态认证盐（拼接后缀部分） |\n\n", staticKeyVal))

	// 2. 通用请求协议与状态码
	sb.WriteString("## 2. 通用请求协议与全局状态码\n\n")
	sb.WriteString("### 2.1 统一响应外层结构\n\n")
	sb.WriteString("所有拉取接口固定返回 HTTP `200`，业务状态通过响应体 JSON 顶层字段 `code` 判定：\n\n")
	sb.WriteString("```json\n{\n  \"code\": 0,\n  \"msg\": \"success\",\n  \"data\": {}\n}\n```\n\n")
	sb.WriteString("| `code` | 含义 | 处理建议 |\n")
	sb.WriteString("| :--- | :--- | :--- |\n")
	sb.WriteString("| `0` | 请求成功 | 正常解析 `data` 字段 |\n")
	sb.WriteString("| `400` | 缺少必填参数或参数格式错误 | 核对 `bookId`/`chapterId` 或强制日期参数 |\n")
	sb.WriteString("| `401` | 鉴权或 `sign` 验签失败 | 核对密钥、参数字典序拼接规则及 Base64/原始字节 MD5 逻辑 |\n")
	sb.WriteString("| `403` | 来源出口 IP 未在白名单内 | 将贵司出口公网 IP 提供给我方加白 |\n")
	sb.WriteString("| `404` | 书籍或章节不存在/尚未开放拉取 | 请勿重复拉取未上架书籍 |\n")
	sb.WriteString("| `500` | 供稿服务端内部异常 | 建议按指数退避重试 1~3 次 |\n")
	sb.WriteString("| `503` | 拉取网关已暂停开放 | 联系我方运营或技术负责人确认网关状态 |\n\n")

	// 3. 签名规范与测试向量
	sb.WriteString("## 3. 接口签名（`sign`）计算规范与标准测试向量\n\n")
	writeMeituanSignDocSection(&sb, cfg, baseURL, masked)

	// 4. 接口契约明细
	sb.WriteString("## 4. 标准拉取接口契约与字段字典\n\n")
	writeMeituanEndpointsDoc(&sb, baseURL, cfg.RequiredDateParam)

	// 5. 增量同步与上线联调 Checklist
	sb.WriteString("## 5. 推荐同步策略与上线联调 Checklist\n\n")
	sb.WriteString("1. **全量+增量拉取节奏**：建议每 15~30 分钟调用一次 `2.1 /sign/book/list` 获取已上架书单，比对本地 `lastChapterUpdateTime`（时间戳）后，对新增或章节有更新的书籍拉取 `2.2`、`2.3`、`2.4` 及增量 `2.5` 章节正文。\n")
	sb.WriteString("2. **内容排版约定**：`2.5` 返回的 `content` 字段已由服务端标准化为双换行符 `\\n\\n` 分段，可直接按段落渲染或入库。\n")
	sb.WriteString("3. **联调核对清单**：\n")
	sb.WriteString("   - [ ] 公网出口 IP 已确认（如需加白已同步给供稿方）\n")
	sb.WriteString("   - [ ] 使用「3.2 标准测试向量」核对本地签名计算结果与示例 `sign` 100% 一致\n")
	sb.WriteString("   - [ ] `2.1 /sign/book/list` 返回 `code=0` 且可正常解析书单数组\n")
	sb.WriteString("   - [ ] `2.2`~`2.5` 详情/卷/目录/正文接口返回 `code=0` 且付费字段校验无误\n")
	sb.WriteString("   - [ ] 异常签名请求已确认被正常拦截返回 `code=401`\n")

	return filename, sb.String()
}

func writeMeituanSignDocSection(sb *strings.Builder, cfg model.PlatformPullConfig, baseURL string, masked bool) {
	sb.WriteString("### 3.1 签名算法步骤（HMAC-SHA1 + 原始字节 MD5）\n\n")
	sb.WriteString("1. **筛选并排序业务参数**：收集除 `sign` 之外所有**非空** Query 参数，按参数名 ASCII 字典序升序排列（等价于 Java `TreeMap<String, Object>`）。\n")
	sb.WriteString("2. **拼接参数串**：按 `key1=value1&key2=value2` 格式拼接（末尾无 `&`；若接口无业务参数，拼接串为空字符串 `\"\"`）。\n")
	sb.WriteString("3. **Base64 编码**：对步骤 2 得到的 UTF-8 字节串执行标准 Base64 编码，得到字符串 `base64EncodedStr`。\n")
	sb.WriteString("4. **构造 HMAC 密钥**：`sha1Key = APP_SECRET + appSeverAuthStaticKey`（直接字符串拼接）。\n")
	sb.WriteString("5. **计算 HMAC-SHA1 原始字节**：使用 `sha1Key` 对 `base64EncodedStr` 的 UTF-8 字节计算 `HMAC-SHA1`，得到 **20 字节原始二进制摘要**。\n")
	sb.WriteString("6. **计算 MD5**：直接对步骤 5 的 **20 字节原始二进制数组**计算 `MD5`，输出 **32 位小写十六进制字符串**即为 `sign`。\n\n")
	sb.WriteString("> ⚠️ **关键防坑提示**：步骤 6 必须直接对 `HMAC-SHA1` 返回的 **20 字节原始 `byte[]`** 计算 MD5，**切勿**先转成 40 位十六进制字符串再做 MD5！\n\n")

	sb.WriteString("### 3.2 标准签名测试向量（可直接用于自测验签实现）\n\n")
	vecParams := map[string]string{
		"bookId":    "MT0001",
		"chapterId": "CH10001_0",
	}
	if strings.TrimSpace(cfg.RequiredDateParam) != "" {
		vecParams[strings.TrimSpace(cfg.RequiredDateParam)] = "2026-11-28"
	}
	if masked {
		sb.WriteString("> 当前为**密钥脱敏版**文档，为防止泄露真实密钥推导，未输出真实测试向量；完整版文档将自动基于当前线上真实密钥生成可直接联调的测试向量。\n\n")
	} else {
		steps := sign.Compute(vecParams, cfg.AppSecret, cfg.AppSeverAuthStaticKey)
		sb.WriteString(fmt.Sprintf("- **示例请求参数**：`bookId=MT0001`, `chapterId=CH10001_0`%s\n", func() string {
			if strings.TrimSpace(cfg.RequiredDateParam) != "" {
				return fmt.Sprintf(", `%s=2026-11-28`", strings.TrimSpace(cfg.RequiredDateParam))
			}
			return ""
		}()))
		sb.WriteString(fmt.Sprintf("- **1. TreeMap 升序拼接**：`%s`\n", steps.JoinedStr))
		sb.WriteString(fmt.Sprintf("- **2. UTF-8 Base64**：`%s`\n", steps.Base64EncodedStr))
		sb.WriteString(fmt.Sprintf("- **3. sha1Key**：`%s`\n", steps.Sha1Key))
		sb.WriteString(fmt.Sprintf("- **4. HMAC-SHA1 (Hex 示意)**：`%s`\n", steps.HmacSha1Hex))
		sb.WriteString(fmt.Sprintf("- **5. 最终 `sign`**：`%s`\n\n", steps.Sign))
	}

	sb.WriteString("### 3.3 多语言参考实现\n\n")
	sb.WriteString("#### Java 8+ 标准签名方法\n\n")
	sb.WriteString("```java\nimport javax.crypto.Mac;\nimport javax.crypto.spec.SecretKeySpec;\nimport java.nio.charset.StandardCharsets;\nimport java.security.MessageDigest;\nimport java.util.*;\n\npublic class MeituanSignUtil {\n    public static String sign(Map<String, Object> params, String appSecret, String staticKey) throws Exception {\n        TreeMap<String, String> sorted = new TreeMap<>();\n        for (Map.Entry<String, Object> e : params.entrySet()) {\n            if (\"sign\".equals(e.getKey()) || e.getValue() == null) continue;\n            String val = String.valueOf(e.getValue());\n            if (!val.isEmpty()) sorted.put(e.getKey(), val);\n        }\n        StringBuilder sb = new StringBuilder();\n        for (Map.Entry<String, String> e : sorted.entrySet()) {\n            if (sb.length() > 0) sb.append('&');\n            sb.append(e.getKey()).append('=').append(e.getValue());\n        }\n        String base64Str = Base64.getEncoder().encodeToString(sb.toString().getBytes(StandardCharsets.UTF_8));\n        Mac mac = Mac.getInstance(\"HmacSHA1\");\n        mac.init(new SecretKeySpec((appSecret + staticKey).getBytes(StandardCharsets.UTF_8), \"HmacSHA1\"));\n        byte[] hmacBytes = mac.doFinal(base64Str.getBytes(StandardCharsets.UTF_8));\n        byte[] md5Bytes = MessageDigest.getInstance(\"MD5\").digest(hmacBytes);\n        StringBuilder hex = new StringBuilder(32);\n        for (byte b : md5Bytes) hex.append(String.format(\"%02x\", b & 0xff));\n        return hex.toString();\n    }\n}\n```\n\n")

	sb.WriteString("#### Python 3 标准示例\n\n")
	sb.WriteString("```python\nimport base64, hashlib, hmac\n\ndef compute_meituan_sign(params: dict, app_secret: str, static_key: str) -> str:\n    items = sorted((k, str(v)) for k, v in params.items() if k != \"sign\" and v not in (None, \"\"))\n    joined = \"&\".join(f\"{k}={v}\" for k, v in items)\n    b64 = base64.b64encode(joined.encode(\"utf-8\")).decode(\"ascii\")\n    key = (app_secret + static_key).encode(\"utf-8\")\n    hmac_bytes = hmac.new(key, b64.encode(\"utf-8\"), hashlib.sha1).digest()\n    return hashlib.md5(hmac_bytes).hexdigest()\n```\n\n")

	sampleDateQ := ""
	if strings.TrimSpace(cfg.RequiredDateParam) != "" {
		sampleDateQ = fmt.Sprintf("&%s=2026-11-28", strings.TrimSpace(cfg.RequiredDateParam))
	}
	sb.WriteString("#### cURL 请求示例\n\n")
	sb.WriteString(fmt.Sprintf("```bash\ncurl -G \"%s/book/info\" \\\n  --data-urlencode \"bookId=MT0001\" \\\n  --data-urlencode \"sign=<计算得到的32位小写sign>\"\n# 若配置了必填日期参数，请一并携带%s\n```\n\n", baseURL, sampleDateQ))
}

func dateParamRowMarkdown(requiredDateParam string) string {
	p := strings.TrimSpace(requiredDateParam)
	if p == "" {
		return ""
	}
	return fmt.Sprintf("| `%s` | `string` | 是 | 强制日期/时间戳校验参数（须参与 `sign` 计算） |\n", p)
}

func writeMeituanEndpointsDoc(sb *strings.Builder, baseURL, requiredDateParam string) {
	dateRow := dateParamRowMarkdown(requiredDateParam)
	sb.WriteString("| 编号 | 方法与路径 | 接口说明 | 必传业务参数 |\n")
	sb.WriteString("| :--- | :--- | :--- | :--- |\n")
	sb.WriteString("| `2.1` | `GET /sign/book/list` | 查询已开放拉取书籍列表 | `sign` |\n")
	sb.WriteString("| `2.2` | `GET /book/info` | 查询书籍详情与计费元信息 | `bookId`, `sign` |\n")
	sb.WriteString("| `2.3` | `GET /volume/list` | 查询书籍关联卷列表 | `bookId`, `sign` |\n")
	sb.WriteString("| `2.4` | `GET /chapter/list` | 查询书籍关联章节目录与收费节点 | `bookId`, `sign` |\n")
	sb.WriteString("| `2.5` | `GET /chapter/content` | 查询单章标准化正文内容 | `bookId`, `chapterId`, `sign` |\n\n")

	// 2.1
	sb.WriteString("### 4.1 `[2.1]` 查询供应商书籍列表\n\n")
	sb.WriteString(fmt.Sprintf("- **请求地址**：`GET %s/sign/book/list?sign={sign}`\n\n", baseURL))
	sb.WriteString("| Query 参数 | 类型 | 必填 | 说明 |\n| :--- | :--- | :--- | :--- |\n")
	sb.WriteString(dateRow)
	sb.WriteString("| `sign` | `string` | 是 | 32位小写十六进制签名 |\n\n")
	sb.WriteString("**返回 `data` 数组字段**：`bookId`（书籍唯一 ID）、`bookName`（书籍名称）。\n\n")
	sb.WriteString("```json\n{\n  \"code\": 0,\n  \"msg\": \"success\",\n  \"data\": [\n    { \"bookId\": \"MT0001\", \"bookName\": \"示例书籍名称\" }\n  ]\n}\n```\n\n")

	// 2.2
	sb.WriteString("### 4.2 `[2.2]` 查询书籍详情信息\n\n")
	sb.WriteString(fmt.Sprintf("- **请求地址**：`GET %s/book/info?bookId={bookId}&sign={sign}`\n\n", baseURL))
	sb.WriteString("| Query 参数 | 类型 | 必填 | 说明 |\n| :--- | :--- | :--- | :--- |\n")
	sb.WriteString("| `bookId` | `string` | 是 | 书籍 ID |\n")
	sb.WriteString(dateRow)
	sb.WriteString("| `sign` | `string` | 是 | 签名校验串 |\n\n")
	sb.WriteString("| 响应 `data` 字段 | 类型 | 说明 |\n| :--- | :--- | :--- |\n")
	sb.WriteString("| `bookName` | `string` | 书名 |\n")
	sb.WriteString("| `authorName` | `string` | 作者笔名 |\n")
	sb.WriteString("| `coverImageUrl` | `string` | 封面图片公网 URL |\n")
	sb.WriteString("| `introduction` | `string` | 书籍简介 |\n")
	sb.WriteString("| `cate1Name` / `cate2Name` / `cate3Name` | `string` | 一/二/三级类目（一级固定 `男频` / `女频` / `出版`） |\n")
	sb.WriteString("| `wordCount` | `number` | 总字数 |\n")
	sb.WriteString("| `keyword` / `bookTag` | `string` | 英文逗号 `,` 分隔的关键字与标签 |\n")
	sb.WriteString("| `bookStatus` | `number` | 连载状态：`1` 连载中 / `2` 暂停 / `3` 已完本 |\n")
	sb.WriteString("| `rank` / `grade` | `number`/`string` | 排序权重与作品评级（`S`/`A`/`B`/`C`） |\n")
	sb.WriteString("| `isShort` | `boolean` | 是否短篇 |\n")
	sb.WriteString("| `isPaid` | `boolean` | 是否付费书籍 |\n")
	sb.WriteString("| `priceType` | `number` | 仅付费书返回：`1` 按章付费 / `2` 整本买断 |\n")
	sb.WriteString("| `price` | `number` | 仅 `priceType=2` 整本买断时返回，单位：**分** |\n")
	sb.WriteString("| `lastChapterUpdateTime` | `number` | 最近更新毫秒时间戳 |\n\n")

	// 2.3
	sb.WriteString("### 4.3 `[2.3]` 查询书籍关联卷列表\n\n")
	sb.WriteString(fmt.Sprintf("- **请求地址**：`GET %s/volume/list?bookId={bookId}&sign={sign}`\n\n", baseURL))
	sb.WriteString("| 响应 `data[]` 字段 | 类型 | 说明 |\n| :--- | :--- | :--- |\n")
	sb.WriteString("| `bookId` | `string` | 书籍 ID |\n")
	sb.WriteString("| `volumeId` | `string` | 卷 ID（无分卷默认返回 `\"-1\"`） |\n")
	sb.WriteString("| `volumeName` | `string` | 卷名称（无分卷默认 `\"正文\"`） |\n")
	sb.WriteString("| `volumeIndex` | `number` | 卷排序序号（从 `1` 开始） |\n\n")

	// 2.4
	sb.WriteString("### 4.4 `[2.4]` 查询书籍关联章节列表\n\n")
	sb.WriteString(fmt.Sprintf("- **请求地址**：`GET %s/chapter/list?bookId={bookId}&sign={sign}`\n\n", baseURL))
	sb.WriteString("| 响应 `data[]` 字段 | 类型 | 说明 |\n| :--- | :--- | :--- |\n")
	sb.WriteString("| `bookId` / `chapterId` / `volumeId` | `string` | 书籍、章节及所属卷 ID |\n")
	sb.WriteString("| `chapterName` | `string` | 章节标题 |\n")
	sb.WriteString("| `chapterIndex` | `number` | 章节顺序索引（从 `0` 连续递增） |\n")
	sb.WriteString("| `wordCount` | `number` | 本章有效字数 |\n")
	sb.WriteString("| `updateTime` | `number` | 章节更新毫秒时间戳 |\n")
	sb.WriteString("| `isPaid` | `boolean` | 本章是否收费 |\n")
	sb.WriteString("| `price` | `number` | 仅按章付费且 `isPaid=true` 时返回，单位：**分** |\n")
	sb.WriteString("| `freeViewRate` | `number` | 仅 `isPaid=true` 时返回，付费章试读比例 `0~100`（%） |\n\n")

	// 2.5
	sb.WriteString("### 4.5 `[2.5]` 查询章节正文内容\n\n")
	sb.WriteString(fmt.Sprintf("- **请求地址**：`GET %s/chapter/content?bookId={bookId}&chapterId={chapterId}&sign={sign}`\n\n", baseURL))
	sb.WriteString("| Query 参数 | 类型 | 必填 | 说明 |\n| :--- | :--- | :--- | :--- |\n")
	sb.WriteString("| `bookId` | `string` | 是 | 书籍 ID |\n")
	sb.WriteString("| `chapterId` | `string` | 是 | 章节 ID |\n")
	sb.WriteString(dateRow)
	sb.WriteString("| `sign` | `string` | 是 | 签名校验串 |\n\n")
	sb.WriteString("```json\n{\n  \"code\": 0,\n  \"msg\": \"success\",\n  \"data\": {\n    \"bookId\": \"MT0001\",\n    \"chapterId\": \"CH10001_0\",\n    \"content\": \"第一段正文内容。\\n\\n第二段正文内容。\"\n  }\n}\n```\n\n")
}
