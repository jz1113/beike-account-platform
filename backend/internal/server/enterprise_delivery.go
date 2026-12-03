package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	yuntuembed "beike.local/cloud/src/backend/embed"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

// ListDeliveryTargets 根据登录员工或供应商白名单权限返回可投递的内容管理项目与小说书目候选。
func (b *YuntuBridge) ListDeliveryTargets(_ context.Context, aigcUserID int64, bookKeyword string) (yuntuembed.DeliveryTargetsView, error) {
	u, err := b.server.store.GetUserByID(aigcUserID)
	if err != nil || u == nil || u.Role == "c_user" || u.Status != 1 || !b.server.isUserYuntuEffective(u) {
		return yuntuembed.DeliveryTargetsView{}, errors.New("当前账号或其所属项目未开放创作空间权限")
	}
	isAdmin := u.Role == "admin"
	targets := make([]yuntuembed.DeliveryTargetOption, 0, 4)
	if isAdmin || u.HasProject("jd_graphic") {
		targets = append(targets, yuntuembed.DeliveryTargetOption{
			Key:         "jd_graphic",
			Label:       "京东 · 京东图文",
			Description: "直投京东图文种草稿件列表（自动经过违禁词与查重校验）",
			MediaKind:   "image",
		})
	}
	if isAdmin || u.HasProject("jd_video") {
		targets = append(targets, yuntuembed.DeliveryTargetOption{
			Key:         "jd_video",
			Label:       "京东 · 京东视频",
			Description: "直投京东短视频素材与封面待审稿件队列",
			MediaKind:   "video",
		})
	}
	var novelBooks []yuntuembed.DeliveryNovelBookOption
	if isAdmin || u.HasProject("meituan_novel") {
		targets = append(targets, yuntuembed.DeliveryTargetOption{
			Key:         "meituan_novel",
			Label:       "美团 · 小说封面图",
			Description: "直接更新美团小说书籍的封面配图（支持按书名检索）",
			MediaKind:   "image",
		})
		scopeOrgID := int64(0)
		if u.IsExternalSupplier() {
			scopeOrgID = u.OrgID
		}
		if books, bErr := b.server.store.ListBooksScoped(false, scopeOrgID); bErr == nil {
			kw := strings.ToLower(strings.TrimSpace(bookKeyword))
			novelBooks = make([]yuntuembed.DeliveryNovelBookOption, 0, 30)
			for _, bk := range books {
				if kw != "" && !strings.Contains(strings.ToLower(bk.BookName), kw) &&
					!strings.Contains(strings.ToLower(bk.BookID), kw) &&
					!strings.Contains(strings.ToLower(bk.AuthorName), kw) {
					continue
				}
				novelBooks = append(novelBooks, yuntuembed.DeliveryNovelBookOption{
					BookID:        bk.BookID,
					BookName:      bk.BookName,
					AuthorName:    bk.AuthorName,
					CoverImageURL: bk.CoverImageURL,
				})
				if len(novelBooks) >= 30 {
					break
				}
			}
		}
	}
	if isAdmin || (!u.IsExternalSupplier() && u.Role == "biz_lead") {
		targets = append(targets, yuntuembed.DeliveryTargetOption{
			Key:         "datacenter_material",
			Label:       "资料中心 · 资产素材库",
			Description: "沉淀为内部项目参考素材或标杆视觉资料库资产",
			MediaKind:   "mixed",
		})
	}
	return yuntuembed.DeliveryTargetsView{
		Targets:    targets,
		NovelBooks: novelBooks,
	}, nil
}

// ListWorkspaceWorkOrders 返回创作空间可领取的企业工单（实现 yuntuembed.EnterpriseWorkOrderBridge）。
// 仅限内部员工/外部供应商账号；供应商只能看到本机构或指派给自己的未完结工单。
func (b *YuntuBridge) ListWorkspaceWorkOrders(_ context.Context, aigcUserID int64, targetProject string) ([]yuntuembed.WorkspaceWorkOrderItem, error) {
	u, err := b.server.store.GetUserByID(aigcUserID)
	if err != nil || u == nil || u.Role == "c_user" || u.Status != 1 || !b.server.isUserYuntuEffective(u) {
		return nil, errors.New("当前账号或其所属项目未开放创作空间权限")
	}
	orders, err := b.server.store.ListWorkspaceWorkOrders(u, strings.TrimSpace(targetProject))
	if err != nil {
		return nil, fmt.Errorf("查询创作空间工单失败: %w", err)
	}
	items := make([]yuntuembed.WorkspaceWorkOrderItem, 0, len(orders))
	for _, o := range orders {
		items = append(items, yuntuembed.WorkspaceWorkOrderItem{
			ID:            o.ID,
			TargetProject: o.BizLine,
			Title:         o.Title,
			BookID:        o.BookID,
			BookTitle:     o.BookTitle,
			SkuID:         o.SkuID,
			ProductName:   o.ProductName,
			ProductURL:    o.ProductURL,
			Category:      o.Category,
			DurationSec:   o.DurationSec,
			AspectRatio:   o.AspectRatio,
			Status:        o.Status,
		})
	}
	return items, nil
}

// userCanAccessWorkOrder 判断账号是否有权领取并回填指定工单（超管/内部按项目授权，供应商按机构或指派人）。
func userCanAccessWorkOrder(u *model.User, wo *model.BizWorkOrder) bool {
	if u == nil || wo == nil {
		return false
	}
	if u.Role == "admin" {
		return true
	}
	if !u.HasProject(wo.BizLine) {
		return false
	}
	if u.IsExternalSupplier() {
		return wo.OrgID == u.OrgID || wo.AssigneeUserID == u.ID
	}
	return true
}

// fillDeliveryInputFromWorkOrder 以工单要求补全投递请求中缺失的业务字段（请求显式填写的值优先）。
func fillDeliveryInputFromWorkOrder(in yuntuembed.ProjectDeliveryInput, wo *model.BizWorkOrder) yuntuembed.ProjectDeliveryInput {
	if strings.TrimSpace(in.Title) == "" {
		in.Title = wo.Title
	}
	if strings.TrimSpace(in.SkuID) == "" {
		in.SkuID = wo.SkuID
	}
	if strings.TrimSpace(in.ProductName) == "" {
		in.ProductName = wo.ProductName
	}
	if strings.TrimSpace(in.ProductURL) == "" {
		in.ProductURL = wo.ProductURL
	}
	if strings.TrimSpace(in.Category) == "" {
		in.Category = wo.Category
	}
	if strings.TrimSpace(in.BookID) == "" {
		in.BookID = wo.BookID
	}
	if in.DurationSec <= 0 {
		in.DurationSec = wo.DurationSec
	}
	if strings.TrimSpace(in.AspectRatio) == "" {
		in.AspectRatio = wo.AspectRatio
	}
	return in
}

// DeliverToProject 直接将云图创作完成的字节内容写入 AIGC 宿主目录并创建/更新对应业务记录。
// 支持幂等键（防网络重试重复建档）与工单回填（成功后工单置为 delivered）。
func (b *YuntuBridge) DeliverToProject(_ context.Context, aigcUserID int64, input yuntuembed.ProjectDeliveryInput) (yuntuembed.ProjectDeliveryResult, error) {
	u, err := b.server.store.GetUserByID(aigcUserID)
	if err != nil || u == nil || u.Role == "c_user" || u.Status != 1 || !b.server.isUserYuntuEffective(u) {
		return yuntuembed.ProjectDeliveryResult{}, errors.New("当前账号或其所属项目未开放创作空间权限")
	}
	if len(input.MediaItems) == 0 {
		return yuntuembed.ProjectDeliveryResult{}, errors.New("没有可投递的媒体内容")
	}
	target := strings.TrimSpace(input.TargetProject)
	switch target {
	case "jd_graphic", "jd_video", "meituan_novel", "datacenter_material":
	default:
		return yuntuembed.ProjectDeliveryResult{}, errors.New("不支持的投递目标项目")
	}

	idemKey := strings.TrimSpace(input.IdempotencyKey)
	if idemKey != "" {
		rec, err := b.server.store.FindDeliveryIdempotency(u.ID, idemKey)
		if err != nil {
			return yuntuembed.ProjectDeliveryResult{}, err
		}
		if rec != nil {
			if rec.TargetProject != target {
				return yuntuembed.ProjectDeliveryResult{}, errors.New("该投递编号已用于其他目标项目")
			}
			return decodeDeliveryReceipt(rec.ResultJSON)
		}
	}

	// 工单校验：必须存在、未完结、业务线匹配且账号有权领取
	var workOrder *model.BizWorkOrder
	var orderID int64
	if rawWO := strings.TrimSpace(input.WorkOrderID); rawWO != "" {
		woID, pErr := strconv.ParseInt(rawWO, 10, 64)
		if pErr != nil || woID <= 0 {
			return yuntuembed.ProjectDeliveryResult{}, errors.New("无效的工单编号")
		}
		wo, gErr := b.server.store.GetBizWorkOrder(woID)
		if gErr != nil {
			return yuntuembed.ProjectDeliveryResult{}, fmt.Errorf("查询工单失败: %w", gErr)
		}
		if wo == nil {
			return yuntuembed.ProjectDeliveryResult{}, errors.New("工单不存在")
		}
		if wo.BizLine != target {
			return yuntuembed.ProjectDeliveryResult{}, errors.New("工单所属业务线与投递目标不一致")
		}
		if !userCanAccessWorkOrder(u, wo) {
			return yuntuembed.ProjectDeliveryResult{}, errors.New("无权使用该工单投递")
		}
		input = fillDeliveryInputFromWorkOrder(input, wo)
		workOrder = wo
		orderID = wo.ID
	}

	created := false
	commit := func(write func(*store.DeliveryWriter) (yuntuembed.ProjectDeliveryResult, error)) (yuntuembed.ProjectDeliveryResult, error) {
		receipt, err := b.server.store.CommitProjectDelivery(u.ID, idemKey, target, orderID, func(w *store.DeliveryWriter) (string, string, error) {
			result, err := write(w)
			if err != nil {
				return "", "", err
			}
			raw, err := json.Marshal(result)
			created = true
			return result.RecordID, string(raw), err
		})
		if err != nil {
			return yuntuembed.ProjectDeliveryResult{}, err
		}
		return decodeDeliveryReceipt(receipt)
	}
	var result yuntuembed.ProjectDeliveryResult
	switch target {
	case "jd_graphic", "jd_video":
		result, err = b.deliverToJD(u, target, input, commit)
	case "meituan_novel":
		result, err = b.deliverToMeituanNovel(u, input, commit)
	default:
		result, err = b.deliverToDatacenter(u, input, commit)
	}
	if err == nil && created && workOrder != nil {
		b.server.store.RecordBizLog(target, workOrder.OrgID, workOrder.OrgName, u.ID, u.Nickname, "工单投递完成", workOrder.Title, fmt.Sprintf("workOrderId=%d recordId=%s", workOrder.ID, result.RecordID))
	}
	return result, err
}

type deliveryCommit func(func(*store.DeliveryWriter) (yuntuembed.ProjectDeliveryResult, error)) (yuntuembed.ProjectDeliveryResult, error)

func decodeDeliveryReceipt(raw string) (yuntuembed.ProjectDeliveryResult, error) {
	var result yuntuembed.ProjectDeliveryResult
	if err := json.Unmarshal([]byte(raw), &result); err != nil || result.RecordID == "" {
		return yuntuembed.ProjectDeliveryResult{}, errors.New("已保存的投递回执不完整")
	}
	return result, nil
}

// probeVideoDurationSec 使用系统 ffprobe 探测视频真实秒数；未安装 ffprobe 或探测失败时返回 0（由上层保持原逻辑）。
func probeVideoDurationSec(path string) int {
	bin, err := exec.LookPath("ffprobe")
	if err != nil {
		return 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "-v", "error", "-show_entries", "format=duration", "-of", "default=noprint_wrappers=1:nokey=1", path).Output()
	if err != nil {
		return 0
	}
	sec, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil || sec <= 0 {
		return 0
	}
	return int(sec + 0.5)
}

func resolveDeliveryExt(item yuntuembed.ProjectDeliveryMediaItem, fallbackExt string) string {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(item.Filename)))
	if ext != "" {
		return ext
	}
	if exts, _ := mime.ExtensionsByType(item.MimeType); len(exts) > 0 {
		return strings.ToLower(exts[0])
	}
	return fallbackExt
}

func (b *YuntuBridge) deliverToJD(u *model.User, target string, input yuntuembed.ProjectDeliveryInput, commit deliveryCommit) (yuntuembed.ProjectDeliveryResult, error) {
	if u.Role != "admin" && !u.HasProject(target) {
		return yuntuembed.ProjectDeliveryResult{}, errors.New("无权投递至该京东业务板块")
	}
	bizType := "graphic"
	targetLabel := "京东 · 京东图文"
	managePath := "/manage/jd/graphic"
	if target == "jd_video" {
		bizType = "video"
		targetLabel = "京东 · 京东视频"
		managePath = "/manage/jd/video"
	}

	title := strings.TrimSpace(input.Title)
	if title == "" {
		title = strings.TrimSpace(input.ProductName)
	}
	if title == "" {
		title = fmt.Sprintf("云图创作-%s", time.Now().Format("0102-1504"))
	}

	skuID := strings.TrimSpace(input.SkuID)
	if skuID == "" {
		return yuntuembed.ProjectDeliveryResult{}, errors.New("请填写商品 SKU 后再投递至京东项目")
	}

	for _, it := range input.MediaItems {
		fallback := ".png"
		if strings.HasPrefix(it.MimeType, "video/") {
			fallback = ".mp4"
		}
		ext := resolveDeliveryExt(it, fallback)
		if !isAllowedJdExt(bizType, ext) {
			return yuntuembed.ProjectDeliveryResult{}, fmt.Errorf("投递至%s的文件扩展名不支持: %s", targetLabel, ext)
		}
	}

	// 第一步：先把全部媒体落盘到唯一暂存目录；任一文件写入失败则整体清理，绝不产生「有稿件记录却缺文件」的半成品
	jdRoot := filepath.Join(b.server.store.DataDir(), "jd")
	if err := os.MkdirAll(jdRoot, 0o755); err != nil {
		return yuntuembed.ProjectDeliveryResult{}, fmt.Errorf("创建京东素材目录失败: %w", err)
	}
	stagingDir, err := os.MkdirTemp(jdRoot, ".pending-")
	if err != nil {
		return yuntuembed.ProjectDeliveryResult{}, fmt.Errorf("创建京东素材暂存目录失败: %w", err)
	}
	defer os.RemoveAll(stagingDir)

	type stagedJdFile struct {
		storedName string
		origName   string
		mimeType   string
		size       int64
		isVideo    bool
		remoteURL  string
	}
	staged := make([]stagedJdFile, 0, len(input.MediaItems))
	nowMs := time.Now().UnixMilli()
	for idx, it := range input.MediaItems {
		fallback := ".png"
		if strings.HasPrefix(it.MimeType, "video/") {
			fallback = ".mp4"
		}
		ext := resolveDeliveryExt(it, fallback)
		storedName := fmt.Sprintf("yuntu_%d_%d%s", nowMs, idx+1, ext)
		if err := os.WriteFile(filepath.Join(stagingDir, storedName), it.Data, 0o644); err != nil {
			return yuntuembed.ProjectDeliveryResult{}, fmt.Errorf("保存投递媒体失败: %w", err)
		}
		origName := filepath.Base(strings.TrimSpace(it.Filename))
		if origName == "" || origName == "." || origName == "/" {
			origName = storedName
		}
		mimeType := it.MimeType
		if mimeType == "" {
			mimeType = mime.TypeByExtension(ext)
		}
		remoteURL, upErr := b.server.uploadJdAssetToObjectStore(context.Background(), fmt.Sprintf("delivery/%d", nowMs), storedName, mimeType, it.Data, "")
		if upErr != nil {
			return yuntuembed.ProjectDeliveryResult{}, upErr
		}
		staged = append(staged, stagedJdFile{
			storedName: storedName,
			origName:   origName,
			mimeType:   mimeType,
			size:       int64(len(it.Data)),
			isVideo:    !isAllowedJdExt("graphic", ext),
			remoteURL:  remoteURL,
		})
	}

	// 第二步：京东视频未传时长时，用 ffprobe 探测首个视频文件的真实秒数（无 ffprobe 或探测失败则保持原逻辑）
	durationSec := input.DurationSec
	if target == "jd_video" && durationSec <= 0 {
		for _, sf := range staged {
			if !sf.isVideo {
				continue
			}
			if sec := probeVideoDurationSec(filepath.Join(stagingDir, sf.storedName)); sec > 0 {
				durationSec = sec
				break
			}
		}
	}

	item := model.JdContentItem{
		BizType:      bizType,
		SkuID:        skuID,
		ProductName:  strings.TrimSpace(input.ProductName),
		ProductURL:   strings.TrimSpace(input.ProductURL),
		Category:     strings.TrimSpace(input.Category),
		Channel:      strings.TrimSpace(input.Channel),
		Title:        title,
		BodyText:     input.BodyText,
		DurationSec:  durationSec,
		AspectRatio:  strings.TrimSpace(input.AspectRatio),
		UploaderID:   u.ID,
		UploaderName: u.Nickname,
		OrgID:        u.OrgID,
		OrgName:      u.OrgName,
		AuditStatus:  "pending",
	}
	if msg := b.server.validateJdRules(target, item, len(input.MediaItems), true, true); msg != "" {
		return yuntuembed.ProjectDeliveryResult{}, errors.New(msg)
	}

	var installedDir string
	result, err := commit(func(w *store.DeliveryWriter) (yuntuembed.ProjectDeliveryResult, error) {
		savedID, err := w.InsertJd(item)
		if err != nil {
			return yuntuembed.ProjectDeliveryResult{}, err
		}
		finalDir := filepath.Join(jdRoot, strconv.FormatInt(savedID, 10))
		if _, statErr := os.Lstat(finalDir); !os.IsNotExist(statErr) {
			return yuntuembed.ProjectDeliveryResult{}, fmt.Errorf("稿件目录 %d 已存在或无法访问", savedID)
		}
		if err := os.Rename(stagingDir, finalDir); err != nil {
			return yuntuembed.ProjectDeliveryResult{}, fmt.Errorf("落地京东素材目录失败: %w", err)
		}
		installedDir = finalDir

		files := make([]model.JdMediaFile, 0, len(staged))
		savedURLs := make([]string, 0, len(staged))
		coverURL := ""
		for _, sf := range staged {
			fileURL := sf.remoteURL
			if fileURL == "" {
				fileURL = fmt.Sprintf("/api/jd/files/%d/%s", savedID, sf.storedName)
			}
			if coverURL == "" && !sf.isVideo {
				coverURL = fileURL
			}
			files = append(files, model.JdMediaFile{
				Name:       sf.origName,
				StoredName: sf.storedName,
				MimeType:   sf.mimeType,
				Size:       sf.size,
				URL:        fileURL,
			})
			savedURLs = append(savedURLs, fileURL)
		}
		if err := w.LinkJdMedia(savedID, coverURL, files); err != nil {
			return yuntuembed.ProjectDeliveryResult{}, fmt.Errorf("更新京东稿件媒体索引失败: %w", err)
		}

		return yuntuembed.ProjectDeliveryResult{
			TargetProject: target,
			TargetLabel:   targetLabel,
			RecordID:      strconv.FormatInt(savedID, 10),
			Message:       fmt.Sprintf("已成功投递至%s待审稿件队列（共 %d 个文件）", targetLabel, len(files)),
			ManagePath:    managePath,
			SavedURLs:     savedURLs,
		}, nil
	})
	if installedDir != "" {
		if err == nil {
			b.server.store.RecordBizLog(target, u.OrgID, u.OrgName, u.ID, u.Nickname, "云图直投", title, fmt.Sprintf("SKU=%s, 附件=%d, 时长=%ds", item.SkuID, len(staged), durationSec))
		} else if !errors.Is(err, store.ErrDeliveryCommitUnknown) {
			_ = os.RemoveAll(installedDir)
		}
	}
	return result, err
}

func (b *YuntuBridge) deliverToMeituanNovel(u *model.User, input yuntuembed.ProjectDeliveryInput, commit deliveryCommit) (yuntuembed.ProjectDeliveryResult, error) {
	if u.Role != "admin" && !u.HasProject("meituan_novel") {
		return yuntuembed.ProjectDeliveryResult{}, errors.New("无权投递至美团小说业务")
	}
	bookID := strings.TrimSpace(input.BookID)
	if bookID == "" {
		return yuntuembed.ProjectDeliveryResult{}, errors.New("请选择要更新封面的美团小说书籍")
	}
	bk, err := b.server.store.GetBook(bookID)
	if err != nil || bk == nil {
		return yuntuembed.ProjectDeliveryResult{}, errors.New("未找到指定的美团小说书籍")
	}
	if u.IsExternalSupplier() && bk.OrgID != u.OrgID {
		return yuntuembed.ProjectDeliveryResult{}, errors.New("无权更新其他供应商名下书籍的封面")
	}
	first := input.MediaItems[0]
	ext := resolveDeliveryExt(first, ".png")
	if !isAllowedJdExt("graphic", ext) {
		return yuntuembed.ProjectDeliveryResult{}, errors.New("美团小说封面仅支持 JPG/PNG/WEBP/GIF 图片")
	}
	coverDir := filepath.Join(b.server.store.DataDir(), "covers")
	if err := os.MkdirAll(coverDir, 0o755); err != nil {
		return yuntuembed.ProjectDeliveryResult{}, fmt.Errorf("创建封面存储目录失败: %w", err)
	}
	storedName := "cover_" + uuid.NewString() + ext
	coverPath := filepath.Join(coverDir, storedName)
	// 先写磁盘封面文件，成功后才更新数据库；数据库更新失败时清理刚写入的新封面，避免孤儿文件
	if err := os.WriteFile(coverPath, first.Data, 0o644); err != nil {
		return yuntuembed.ProjectDeliveryResult{}, fmt.Errorf("写入小说封面文件失败: %w", err)
	}
	coverURL := "/api/covers/" + storedName
	oldCover := bk.CoverImageURL
	// 已上架/已审核通过的书籍被覆盖封面后，无论操作者角色，都必须退回待复审；供应商与上传运营即使书籍未上架也沿用原有降级规则
	wasPublished := bk.PublishedToMeituan || bk.AuditStatus == "approved"
	needReview := wasPublished || u.IsExternalSupplier() || u.Role == "biz_uploader"
	var supplierOrg int64
	if u.IsExternalSupplier() {
		supplierOrg = u.OrgID
	}
	written := false
	result, err := commit(func(w *store.DeliveryWriter) (yuntuembed.ProjectDeliveryResult, error) {
		if err := w.SetBookCover(bookID, coverURL, supplierOrg, u.IsExternalSupplier() || u.Role == "biz_uploader"); err != nil {
			return yuntuembed.ProjectDeliveryResult{}, err
		}
		written = true
		return yuntuembed.ProjectDeliveryResult{
			TargetProject: "meituan_novel",
			TargetLabel:   "美团 · 小说封面图",
			RecordID:      bk.BookID,
			Message:       fmt.Sprintf("已将作品设为《%s》的封面图", bk.BookName),
			ManagePath:    "/manage/novel/books",
			SavedURLs:     []string{coverURL},
		}, nil
	})
	if (!written || err != nil) && !errors.Is(err, store.ErrDeliveryCommitUnknown) {
		_ = os.Remove(coverPath)
	}
	if written && err == nil {
		oldShown := oldCover
		if strings.TrimSpace(oldShown) == "" {
			oldShown = "（无）"
		}
		b.server.store.RecordBizLog("meituan_novel", bk.OrgID, bk.OrgName, u.ID, u.Nickname, "云图直投封面", bk.BookName,
			fmt.Sprintf("bookId=%s, 封面 %s -> %s, 已退回待复审=%t", bk.BookID, oldShown, coverURL, needReview))
	}
	return result, err
}

func (b *YuntuBridge) deliverToDatacenter(u *model.User, input yuntuembed.ProjectDeliveryInput, commit deliveryCommit) (yuntuembed.ProjectDeliveryResult, error) {
	if u.Role != "admin" && (u.IsExternalSupplier() || u.Role != "biz_lead") {
		return yuntuembed.ProjectDeliveryResult{}, errors.New("仅平台超管或内部业务主管可将创作资产沉淀至资料中心")
	}
	if u.Role != "admin" && (strings.TrimSpace(input.Channel) == "" || !u.HasProject(strings.TrimSpace(input.Channel))) {
		return yuntuembed.ProjectDeliveryResult{}, errors.New("无权投递至该项目")
	}
	first := input.MediaItems[0]
	ext := resolveDeliveryExt(first, ".png")
	matDir := filepath.Join(b.server.store.DataDir(), "materials")
	if err := os.MkdirAll(matDir, 0o755); err != nil {
		return yuntuembed.ProjectDeliveryResult{}, fmt.Errorf("创建资料库目录失败: %w", err)
	}
	sum := sha256.Sum256(first.Data)
	shaHex := hex.EncodeToString(sum[:])
	storedName := "yuntu-" + uuid.NewString() + ext
	storedPath := filepath.Join(matDir, storedName)
	if err := os.WriteFile(storedPath, first.Data, 0o644); err != nil {
		return yuntuembed.ProjectDeliveryResult{}, fmt.Errorf("保存资料库文件失败: %w", err)
	}

	title := strings.TrimSpace(input.Title)
	if title == "" {
		title = fmt.Sprintf("云图视觉资产-%s", time.Now().Format("0102-1504"))
	}
	projKeys := make([]string, 0, len(u.AllowedProjects))
	if ch := strings.TrimSpace(input.Channel); ch != "" {
		projKeys = append(projKeys, ch)
	} else {
		projKeys = append(projKeys, u.AllowedProjects...)
	}
	scopeType := "project"
	if u.Role == "admin" && len(projKeys) == 0 {
		scopeType = "global"
	}
	scopeType, normKeys, bizScope := store.NormalizeAiCenterScope(scopeType, projKeys, "")
	origName := filepath.Base(strings.TrimSpace(first.Filename))
	if origName == "" || origName == "." || origName == "/" {
		origName = storedName
	}
	mat := model.CenterMaterial{
		Title:       title,
		ScopeType:   scopeType,
		ProjectKeys: normKeys,
		BizScope:    bizScope,
		Category:    firstNonEmptyStr(strings.TrimSpace(input.Category), "视觉参考素材"),
		Tags:        strings.TrimSpace(input.Tags),
		Summary:     firstNonEmptyStr(strings.TrimSpace(input.BodyText), fmt.Sprintf("由 %s 通过创作空间投递", u.Nickname)),
		Content:     strings.TrimSpace(input.BodyText),
		FileName:    origName,
		FilePath:    storedPath,
		FileSize:    int64(len(first.Data)),
		FileSha256:  shaHex[:16],
		MimeType:    firstNonEmptyStr(first.MimeType, mime.TypeByExtension(ext)),
		UpdatedBy:   u.Nickname,
	}
	written := false
	result, err := commit(func(w *store.DeliveryWriter) (yuntuembed.ProjectDeliveryResult, error) {
		savedID, err := w.InsertMaterial(mat)
		if err != nil {
			return yuntuembed.ProjectDeliveryResult{}, fmt.Errorf("保存资料中心记录失败: %w", err)
		}
		written = true
		return yuntuembed.ProjectDeliveryResult{
			TargetProject: "datacenter_material",
			TargetLabel:   "资料中心 · 资产素材库",
			RecordID:      strconv.FormatInt(savedID, 10),
			Message:       fmt.Sprintf("已将作品「%s」存入资料中心资产素材库", title),
			ManagePath:    "/manage/datacenter/materials",
		}, nil
	})
	if (!written || err != nil) && !errors.Is(err, store.ErrDeliveryCommitUnknown) {
		_ = os.Remove(storedPath)
	}
	if written && err == nil {
		b.server.store.RecordBizLog(bizScope, u.OrgID, u.OrgName, u.ID, u.Nickname, "云图投递资料中心", title, "素材编号="+result.RecordID)
	}
	return result, err
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
