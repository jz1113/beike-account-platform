package library

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
)

var ErrLibraryDetailMissing = errors.New("library detail missing")

func LibraryDetail(ctx context.Context, db *sql.DB, workspace, assetType, id string) (json.RawMessage, error) {
	table, columns, ok := libraryAssetTable(assetType)
	if !ok {
		return nil, ErrLibraryDetailMissing
	}
	item, err := loadSharedLibraryItem(ctx, db, table, columns, id, workspace)
	if err == sql.ErrNoRows {
		return nil, ErrLibraryDetailMissing
	}
	if err != nil {
		return nil, err
	}
	registry, status, err := libraryRegistry(ctx, db, workspace, assetType, id)
	if err != nil {
		registry, status = nil, ""
	}
	var fields map[string]any
	if err := json.Unmarshal(item, &fields); err != nil {
		return nil, err
	}
	eligible, reason := libraryProduction(assetType, fields, status)
	extra := []any{}
	if registry != nil {
		extra = append(extra, "registry", registry)
	}
	extra = append(extra, "contentEligible", eligible, "productionBlockReason", reason)
	return extendJSON(item, extra)
}

func libraryRegistry(ctx context.Context, db *sql.DB, workspace, assetType, id string) (json.RawMessage, string, error) {
	var row libraryRegistryRecord
	err := db.QueryRowContext(ctx, `
		SELECT "id", "workspaceId", "assetType", "sourceAssetId", "status", "version", "provenance",
			"sourceRef", "qualityScore", "confidence", "publishedAt", "disabledReason", "createdAt", "updatedAt"
		FROM "PromptAssetRegistry"
		WHERE "workspaceId" = ? AND "assetType" = ? AND "sourceAssetId" = ?`,
		workspace, assetType, id).Scan(
		&row.id, &row.workspace, &row.assetType, &row.sourceID, &row.status, &row.version, &row.provenance,
		&row.sourceRef, &row.quality, &row.confidence, &row.publishedAt, &row.disabledReason, &row.createdAt, &row.updatedAt)
	if err == sql.ErrNoRows {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	body, err := orderedJSON([]any{
		"id", row.id, "workspaceId", row.workspace, "assetType", row.assetType, "sourceAssetId", row.sourceID,
		"status", row.status, "version", row.version, "provenance", row.provenance,
		"sourceRef", libraryNullText(row.sourceRef), "qualityScore", nullFloat(row.quality), "confidence", nullFloat(row.confidence),
		"publishedAt", libraryNullText(row.publishedAt), "disabledReason", libraryNullText(row.disabledReason),
		"createdAt", row.createdAt, "updatedAt", row.updatedAt,
	})
	return body, row.status, err
}

type libraryRegistryRecord struct {
	id, workspace, assetType, sourceID, status, provenance, createdAt, updatedAt string
	version                                                                      int64
	sourceRef, publishedAt, disabledReason                                       sql.NullString
	quality, confidence                                                          sql.NullFloat64
}

func libraryNullText(value sql.NullString) any {
	if !value.Valid {
		return nil
	}
	return value.String
}

func nullFloat(value sql.NullFloat64) any {
	if !value.Valid {
		return nil
	}
	return value.Float64
}

func extendJSON(item json.RawMessage, extra []any) (json.RawMessage, error) {
	body := bytes.TrimSuffix(bytes.TrimRight(item, "\n"), []byte("}"))
	var buf bytes.Buffer
	buf.Write(body)
	for i := 0; i < len(extra); i += 2 {
		buf.WriteByte(',')
		key, err := json.Marshal(extra[i])
		if err != nil {
			return nil, err
		}
		var value bytes.Buffer
		encoder := json.NewEncoder(&value)
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode(extra[i+1]); err != nil {
			return nil, err
		}
		buf.Write(key)
		buf.WriteByte(':')
		buf.Write(bytes.TrimRight(value.Bytes(), "\n"))
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

func libraryProduction(assetType string, fields map[string]any, registryStatus string) (bool, any) {
	issue := visualLibraryIssue(assetType, fields)
	eligible := !placeholderLibraryIdentity(assetType, fields) && issue == ""
	if issue != "" {
		return eligible, issue
	}
	if reason := libraryBlockReason(assetType, fields, registryStatus); reason != "" {
		return eligible, reason
	}
	return eligible, nil
}

func placeholderLibraryIdentity(assetType string, fields map[string]any) bool {
	if assetType != "persona" && assetType != "outfit" {
		return false
	}
	identity := strings.TrimSpace(firstLibraryText(fields, "name", "title"))
	if identity != "" {
		return placeholderIdentityPattern.MatchString(identity)
	}
	description := strings.TrimSpace(firstLibraryText(fields, "description", "reversePrompt"))
	return description == "" || placeholderIdentityPattern.MatchString(description)
}

func visualLibraryIssue(assetType string, fields map[string]any) string {
	if assetType != "persona" && assetType != "outfit" {
		return ""
	}
	title := strings.TrimSpace(firstLibraryText(fields, "title", "name"))
	if assetType == "outfit" {
		if outfitFragmentPattern.MatchString(title) && !outfitWholePattern.MatchString(title) {
			return "仅有衣物局部，不能作为可复用穿搭；请重新拆解或修正分类"
		}
		if libraryText(fields["top"]) != "" || libraryText(fields["bottom"]) != "" {
			if !reusableOutfit(fields) {
				return "未识别到清晰的服装款式，请核对原图后修正"
			}
		}
	}
	if assetType == "persona" && personaFacePattern.MatchString(title) {
		return "没有可辨识的人物面部，不能作为人物资产"
	}
	return ""
}

func libraryBlockReason(assetType string, fields map[string]any, registryStatus string) string {
	if placeholderLibraryIdentity(assetType, fields) {
		return "占位记录，不是可用的人物或穿搭资产"
	}
	if issue := visualLibraryIssue(assetType, fields); issue != "" {
		return issue
	}
	provenance := libraryText(fields["provenance"])
	if provenance == "reference_import" || provenance == "legacy_single" {
		return "参考素材尚未转为生产资产"
	}
	status := registryStatus
	if status == "" {
		status = "published"
	}
	if status != "published" {
		return "资产尚未发布或已停用"
	}
	if assetType == "full_prompt" && !completePromptGroup(fields) {
		return "母本缺少完整的四图分镜"
	}
	return ""
}

func reusableOutfit(fields map[string]any) bool {
	for _, key := range []string{"top", "bottom"} {
		text := strings.TrimSpace(libraryText(fields[key]))
		if text == "" || unknownDetailPattern.MatchString(text) || unknownWordPattern.MatchString(text) {
			continue
		}
		if garmentPattern.MatchString(text) && !outfitFragmentPattern.MatchString(text) {
			return true
		}
	}
	return false
}

func firstLibraryText(fields map[string]any, keys ...string) string {
	for _, key := range keys {
		if text := libraryText(fields[key]); text != "" {
			return text
		}
	}
	return ""
}

func libraryText(value any) string {
	text, _ := value.(string)
	return text
}

var (
	placeholderIdentityPattern = regexp.MustCompile(`^(?:不适用|无法确认|信息不足|未知|未识别|无人物|无人物穿搭|无人(?:像|物|出镜)?(?:穿搭)?|无模特|纯商品|纯静物|无穿搭|无服装)(?:[（(：:，,。\s].*)?$`)
	unknownDetailPattern       = regexp.MustCompile(`无法确认|无法辨认|无法判断|信息不足|不可见|未入(?:画|镜)|未见|看不清|不适用|无人物|无服装|未知`)
	unknownWordPattern         = regexp.MustCompile(`(?i)^(?:无|没有|不明|不详|none|null|unknown)$`)
	garmentPattern             = regexp.MustCompile(`衬衫|T恤|恤衫|上衣|卫衣|毛衣|针织衫|外套|开衫|夹克|西装|大衣|风衣|背心|吊带|连衣裙|半身裙|长裙|短裙|长裤|短裤|牛仔裤|套装|旗袍|礼服`)
	outfitFragmentPattern      = regexp.MustCompile(`局部|仅见|只见|只露|仅露|袖口|衣角|领口|衣袖`)
	outfitWholePattern         = regexp.MustCompile(`套装|连衣裙`)
	personaFacePattern         = regexp.MustCompile(`无人物|无人像|仅.*(?:手部|手指|手臂)|不露脸`)
)

func LibrarySceneDetail(ctx context.Context, db *sql.DB, workspace, id string) (json.RawMessage, error) {
	item, err := loadSharedLibraryItem(ctx, db, "SceneAsset", sceneAssetColumns, id, workspace)
	if err == sql.ErrNoRows {
		return nil, ErrLibraryDetailMissing
	}
	if err != nil {
		return nil, err
	}
	actions, err := listSceneActions(ctx, db, workspace, id, 0)
	if err != nil {
		return nil, err
	}
	shots := sceneDetailShots(id, item, actions)
	registry, status, err := libraryRegistry(ctx, db, workspace, "scene", id)
	if err != nil {
		registry, status = nil, ""
	}
	var fields map[string]any
	if err := json.Unmarshal(item, &fields); err != nil {
		return nil, err
	}
	eligible, reason := libraryProduction("scene", fields, status)
	extra := []any{"actions", actions}
	if registry != nil {
		extra = append(extra, "registry", registry)
	}
	extra = append(extra, "contentEligible", eligible, "productionBlockReason", reason, "shots", shots, "shotCount", len(shots))
	return extendJSON(item, extra)
}

var scenePromptRules = []struct {
	pattern *regexp.Regexp
	replace string
}{
	{regexp.MustCompile(`(?:一张)?(?:真实|高清|唯美)?(?:摄影|人像|商业|胶片|胶卷)?(?:照片|大片|特写|画面)[，,\s]*`), ""},
	{regexp.MustCompile(`(?:一位|一个)?(?:年轻|成熟)?(?:东方|中国|亚洲|金发|金橙色|橙金|橙发|橙卷发|黑发|黑长直|棕发|浅金短发|卷发|短发)?(?:女性|女子|女生|模特|女郎|行人|博主|人物|名媛)`), ""},
	{regexp.MustCompile(`(?:她|他)?(?:留着|蓄着|顶着|剪着|有着)?[^，。；;\n]*(?:卷发|直发|短发|长发|发型|马尾|发夹|头饰|发饰|海星发夹|发带)[，。；;\s]*`), ""},
	{regexp.MustCompile(`(?:双手|单手)?(?:前伸|举至|微举|下垂|放于|搭在|托腮|托下巴|比出|比心|遮阳|掩面|掩嘴|侧立|前倾|盘腿|站立|行走|漫步|奔跑|跳跃|跃起|大笑|露齿甜笑|微笑|欢笑|微表情|神情|眼神|回眸|侧颜)[^，。；;\n]*`), ""},
	{regexp.MustCompile(`(?:身着|身穿|穿着|穿搭|搭配|穿|内搭|外搭|套着|裹着|下穿|下着|系有|系着|系|单肩挂|挂有|肩挎|手提|手拿|手握|背着|挎着|拿着|佩戴|戴有|戴着|脚穿|脚蹬|穿鞋)?[^，。；;\n]*?(?:开衫|衬衫|短裙|长裙|半身裙|连衣裙|百褶裙|蓬蓬裙|马面裙|白裙|黑裙|红裙|吊带裙|蕾丝裙|蕾丝白裙|牛仔裤|长裤|短裤|西裤|休闲裤|夹克|大衣|风衣|西装|T恤|卫衣|外套|针织衫|毛衣|马甲|吊带|上衣|下装|服饰|运动鞋|球鞋|板鞋|高跟鞋|皮鞋|靴子|乐福鞋|凉鞋|镂空凉鞋|拖鞋|围巾|轻纱围巾|薄纱围巾|薄荷绿围巾|淡绿围巾|浅绿围巾|绿色围巾|丝巾|披肩|堆堆袜|袜子|手袋|皮包|小包|背包|手提包|单肩包|斜挎包|草帽|遮阳帽|帽子|贝雷帽|手链|手串|手镯|手圈|戒指|项链|锁骨链|吊坠|耳环|耳饰|耳钉|发饰|发簪|发带|头巾|海星发夹)`), ""},
	{regexp.MustCompile(`(?:^|[，。；;\s])(?:裙|衫|裤|鞋|袜|帽|包|链|饰|装|上衣|下装)[，、。；;\s]*`), " "},
	{regexp.MustCompile(`(?:身着|身穿|穿着|穿搭|搭配|服饰|服装)[：:\s]*[^，。；;\n]*`), ""},
	{regexp.MustCompile(`(?:手腕露|露腕|微挽衣袖|锁骨线条清晰|身材修长|体态优雅)[^，。；;\n]*`), ""},
	{regexp.MustCompile(`(?:呈现)?(?:原生相机直出质感与)?(?:真实)?(?:皮肤次表面散射|次表面散射皮肤|次表面散射|真实皮肤毛孔|微观皮肤肌理|细微毛孔与微小瑕疵|真实皮肤毛孔与微小瑕疵|微透光血色|皮肤纹理|面部细微毛孔|保留毛孔呼吸感|皮肤质感|白皙透光肤质|红润气色)[^，。；;\n]*`), ""},
	{regexp.MustCompile(`[0-9]+mm\s*(?:f\/[0-9.]+)?\s*(?:商业)?\s*(?:35mm\s*RAW)?\s*(?:真实街景全景构图|全景构图)[。，]*`), "真实自然空间透视构图。"},
	{regexp.MustCompile(`(?:85mm|100mm|50mm)?\s*(?:人像特写|人像镜头|特写人像|专业人像|人像摄影|微距视角|特写摄影|人像微距)[^，。；;\n]*`), "真实生活空间环境"},
	{regexp.MustCompile(`(?:大光圈|超浅景深|浅景深|焦外|背景)?\s*(?:高斯散景|奶油般散景|光斑虚化|大面积虚化|柔和虚化|虚化模糊|虚化背景|背景为虚化|虚化)[^，。；;\n]*`), "真实建筑硬装与空间自然透视，真实物理材质微瑕肌理"},
	{regexp.MustCompile(`(?:端坐在|坐在|站立在|奔跑在|漫步在|行走在|倚靠在|停留于|穿梭于|伫立在|迎面走来|走来|走向)`), ""},
	{regexp.MustCompile(`背景(?:是|为|可见|包含|处有)?\s*`), ""},
	{regexp.MustCompile(`边缘光自然自然`), "边缘光自然通透"},
	{regexp.MustCompile(`[，、\s]+([。；;])`), "$1"},
	{regexp.MustCompile(`^[，、；;\s。]+`), ""},
	{regexp.MustCompile(`[，、；;\s]+$`), ""},
	{regexp.MustCompile(`，\s*，+`), "，"},
	{regexp.MustCompile(`、\s*、+`), "、"},
	{regexp.MustCompile(`；\s*；+`), "；"},
	{regexp.MustCompile(`。\s*。+`), "。"},
}

var sceneMotionPattern = regexp.MustCompile(`(?:在)?(?:树影斑驳|绿意盎然|阳光洒满|静谧|开阔)?(?:的)?(?:草坪|石阶|街道|木栈道|茶园|回廊|室内|窗前)?(?:上|前|畔|中|里)?(?:迎面走来|迎面走向|缓缓走来|走来|走向|走去|踱步|转身|回头|凝望|注视|端坐|盘坐|站立|侧立|侧身|托腮|抚发|遮阳|比心|微笑|露齿笑|露齿甜笑|大笑|奔跑|漫步|跳跃|伫立|倚靠|前倾)[^，。；;\n]*`)
var sceneMotionPlace = regexp.MustCompile(`(?:树影斑驳|绿意盎然|阳光洒满|静谧|开阔)?(?:的)?(?:草坪|石阶|街道|木栈道|茶园|回廊|室内|窗前)`)

var (
	carPattern      = regexp.MustCompile(`车|副驾|驾驶|方向盘|车窗|扶手箱|后座|车内`)
	anatomyHairpin  = regexp.MustCompile(`发簪|簪子|步摇|发饰|发夹|抓夹|发卡|发圈|发带|发绳|发冠|头饰|头花|抹额|hairpin|hair\s*stick|hair\s*clip|hair\s*accessory`)
	anatomyEarring  = regexp.MustCompile(`耳环|耳钉|耳圈|耳坠|耳饰|earring|earrings|ear\s*stud`)
	anatomyNecklace = regexp.MustCompile(`项链|锁骨链|吊坠|项圈|颈链|颈圈|necklace|pendant|choker`)
	anatomyBracelet = regexp.MustCompile(`手镯|手链|手串|镯子|手绳|手排|手环|腕表|手表|bracelet|bangle|wrist\s*watch`)
	anatomyRing     = regexp.MustCompile(`戒指|指环|对戒|钻戒|ring`)
	anatomyBrooch   = regexp.MustCompile(`胸针|领针|brooch`)
	anatomyBag      = regexp.MustCompile(`包|女包|斜挎包|单肩包|手提包|手拿包|托特包|双肩包|小方包|水桶包|皮包|bag|handbag|crossbody`)
	anatomyShoes    = regexp.MustCompile(`鞋|高跟鞋|单鞋|凉鞋|运动鞋|短靴|长靴|马丁靴|靴子|平底鞋|乐福鞋|shoes|boots|heels`)
	anatomyEyewear  = regexp.MustCompile(`眼镜|墨镜|太阳镜|防蓝光眼镜|镜框|glasses|sunglasses|eyewear`)
	anatomyHat      = regexp.MustCompile(`帽子|草帽|渔夫帽|贝雷帽|鸭舌帽|棒球帽|针织帽|宽檐帽|hat|cap|beret`)
	anatomyScarf    = regexp.MustCompile(`围巾|丝巾|披肩|领巾|方巾|scarf|shawl`)
	anatomyApparel  = regexp.MustCompile(`服饰|服装|上衣|衬衫|衬衣|外套|大衣|风衣|卫衣|毛衣|针织|裙|裤|牛仔|t\s*恤|apparel|dress`)
	anatomyPlaced   = regexp.MustCompile(`静物|摆件|陈设|placed`)
	anatomyHeld     = regexp.MustCompile(`手机|水杯|保温杯|数码|held`)
)
