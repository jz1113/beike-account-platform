// Package app is the HTTP front door. Registered routes are served here.
package app

import (
	"net/http"

	"beike.local/cloud/src/backend/internal/canvas"
	httpmiddleware "beike.local/cloud/src/backend/internal/common/http"
	"beike.local/cloud/src/backend/internal/platform/storage"

	"beike.local/cloud/src/backend/internal/assets"
	"beike.local/cloud/src/backend/internal/assistant"
	"beike.local/cloud/src/backend/internal/assistant/extract"
	"beike.local/cloud/src/backend/internal/assistant/sessions"
	"beike.local/cloud/src/backend/internal/auth"
	"beike.local/cloud/src/backend/internal/catalog"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/delivery"
	"beike.local/cloud/src/backend/internal/generate"
	"beike.local/cloud/src/backend/internal/generate/depth"
	"beike.local/cloud/src/backend/internal/generate/export"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/library"
	"beike.local/cloud/src/backend/internal/relay"
	"beike.local/cloud/src/backend/internal/sales"
	"beike.local/cloud/src/backend/internal/system"
)

type route struct {
	pattern   string
	protected bool
	handler   http.Handler
}

func nativeRoutes(cfg config.Config) []route {
	return []route{
		{"POST /api/canvas/mcp", false, canvas.MCP(cfg)},
		{"GET /api/canvas/drafts/{id}", true, canvas.DraftGet(cfg)},
		{"GET /api/health", false, health(cfg)},
		{"POST /api/auth/email/send-code", false, auth.SendEmailCode(cfg)},
		{"POST /api/auth/register", false, auth.Register(cfg)},
		{"POST /api/auth/login/password", false, auth.LoginPassword(cfg)},
		{"POST /api/auth/login/code", false, auth.LoginCode(cfg)},
		{"POST /api/auth/password/reset", false, auth.ResetPassword(cfg)},
		{"POST /api/auth/logout", false, auth.Logout(cfg)},
		{"GET /api/auth/me", false, auth.Me(cfg)},
		{"PUT /api/auth/user/profile", false, auth.UpdateProfile(cfg)},
		{"PUT /api/auth/user/password", false, auth.ChangePassword(cfg)},
		{"POST /api/admin/auth/login", false, auth.AdminLogin(cfg)},
		{"POST /api/admin/auth/logout", false, auth.AdminLogout(cfg)},
		{"GET /api/admin/auth/me", false, auth.AdminMe(cfg)},
		{"PUT /api/admin/auth/password", false, auth.RequireAdmin(cfg, auth.AdminPasswordUpdate(cfg))},
		{"GET /api/admin/system/auth-policy", false, auth.RequireAdmin(cfg, auth.AdminAuthPolicyGet(cfg))},
		{"PUT /api/admin/system/auth-policy", false, auth.RequireAdmin(cfg, auth.AdminAuthPolicyPut(cfg))},
		{"GET /api/admin/system/smtp", false, auth.RequireAdmin(cfg, auth.AdminSMTPGet(cfg))},
		{"PUT /api/admin/system/smtp", false, auth.RequireAdmin(cfg, auth.AdminSMTPPut(cfg))},
		{"POST /api/admin/system/smtp/test", false, auth.RequireAdmin(cfg, auth.AdminSMTPTest(cfg))},
		{"GET /api/relay/catalog", false, relay.UserCatalog(cfg)},
		{"GET /api/relay/account", true, relay.UserAccount(cfg)},
		{"POST /api/relay/redeem", true, relay.UserRedeemCode(cfg)},
		{"POST /api/relay/keys/bind", true, relay.UserBindKey(cfg)},
		{"GET /api/admin/overview", false, auth.RequireAdmin(cfg, relay.AdminOverview(cfg))},
		{"GET /api/admin/channels", false, auth.RequireAdmin(cfg, relay.AdminChannelsList(cfg))},
		{"POST /api/admin/channels", false, auth.RequireAdmin(cfg, relay.AdminChannelCreate(cfg))},
		{"PUT /api/admin/channels/{id}", false, auth.RequireAdmin(cfg, relay.AdminChannelUpdate(cfg))},
		{"DELETE /api/admin/channels/{id}", false, auth.RequireAdmin(cfg, relay.AdminChannelDelete(cfg))},
		{"POST /api/admin/channels/{id}/recharge", false, auth.RequireAdmin(cfg, relay.AdminChannelRecharge(cfg))},
		{"POST /api/admin/channels/{id}/bindings", false, auth.RequireAdmin(cfg, relay.AdminChannelBindingUpsert(cfg))},
		{"POST /api/admin/channels/{id}/bindings/{bindingId}/verify", false, auth.RequireAdmin(cfg, relay.AdminChannelBindingVerify(cfg))},
		{"POST /api/admin/channels/{id}/verify-all", false, auth.RequireAdmin(cfg, relay.AdminChannelVerifyAll(cfg))},
		{"POST /api/admin/channels/{id}/sync-balance", false, auth.RequireAdmin(cfg, relay.AdminChannelSyncBalance(cfg))},
		{"POST /api/admin/channels/sync-balances", false, auth.RequireAdmin(cfg, relay.AdminChannelsSyncAll(cfg))},
		{"GET /api/admin/channels/{id}/models", false, auth.RequireAdmin(cfg, relay.AdminChannelDiscoverModels(cfg))},
		{"GET /api/admin/pricing", false, auth.RequireAdmin(cfg, relay.AdminPricingGet(cfg))},
		{"PUT /api/admin/pricing/setting", false, auth.RequireAdmin(cfg, relay.AdminPricingSettingUpdate(cfg))},
		{"POST /api/admin/pricing/models", false, auth.RequireAdmin(cfg, relay.AdminPricingModelCreate(cfg))},
		{"PUT /api/admin/pricing/models/{modelId}", false, auth.RequireAdmin(cfg, relay.AdminPricingModelUpdate(cfg))},
		{"DELETE /api/admin/pricing/models/{modelId}", false, auth.RequireAdmin(cfg, relay.AdminPricingModelDelete(cfg))},
		{"POST /api/admin/pricing/import", false, auth.RequireAdmin(cfg, relay.AdminPricingImport(cfg))},
		{"POST /api/admin/pricing/auto-raise", false, auth.RequireAdmin(cfg, relay.AdminPricingAutoRaise(cfg))},
		{"GET /api/admin/redeem-batches", false, auth.RequireAdmin(cfg, relay.AdminRedeemBatchesList(cfg))},
		{"POST /api/admin/redeem-batches", false, auth.RequireAdmin(cfg, relay.AdminRedeemBatchCreate(cfg))},
		{"POST /api/admin/redeem-batches/{id}/status", false, auth.RequireAdmin(cfg, relay.AdminRedeemBatchStatus(cfg))},
		{"GET /api/admin/keys", false, auth.RequireAdmin(cfg, relay.AdminKeysList(cfg))},
		{"POST /api/admin/keys", false, auth.RequireAdmin(cfg, relay.AdminKeyCreate(cfg))},
		{"POST /api/admin/keys/{id}/topup", false, auth.RequireAdmin(cfg, relay.AdminKeyTopup(cfg))},
		{"POST /api/admin/keys/{id}/status", false, auth.RequireAdmin(cfg, relay.AdminKeyStatus(cfg))},
		{"POST /api/admin/keys/{id}/replace", false, auth.RequireAdmin(cfg, relay.AdminKeyReplaceAndMigrate(cfg))},
		{"GET /api/admin/users", false, auth.RequireAdmin(cfg, relay.AdminUsersList(cfg))},
		{"POST /api/admin/users/{id}/status", false, auth.RequireAdmin(cfg, relay.AdminUserStatus(cfg))},
		{"POST /api/admin/users/{id}/unlock", false, auth.RequireAdmin(cfg, relay.AdminUserUnlock(cfg))},
		{"POST /api/admin/users/{id}/password", false, auth.RequireAdmin(cfg, relay.AdminUserPasswordReset(cfg))},
		{"GET /api/admin/logs", false, auth.RequireAdmin(cfg, relay.AdminLogsList(cfg))},
		{"POST /api/admin/logs/reservations/{id}/reconcile", false, auth.RequireAdmin(cfg, relay.AdminReservationReconcile(cfg))},
		{"POST /api/admin/logs/reservations/{id}/refund", false, auth.RequireAdmin(cfg, relay.AdminReservationRefund(cfg))},
		{"GET /api/assistant/sessions", true, sessions.Sessions(cfg)},
		{"PUT /api/assistant/sessions", true, sessions.SaveSessions(cfg)},
		{"DELETE /api/assistant/sessions", true, sessions.DeleteSession(cfg)},
		{"POST /api/assistant/extract-document", true, extract.ExtractDocument(cfg)},
		{"POST /api/assistant/media", true, assistant.Media(cfg)},
		{"POST /api/assistant/turn/start", true, assistant.StartTurn(cfg)},
		{"POST /api/assistant/turn/approve", true, assistant.ApproveTurn(cfg)},
		{"POST /api/assistant/turn/interrupt", true, assistant.InterruptTurn(cfg)},
		{"POST /api/assistant/turn/seal-unclaimed", true, assistant.SealUnclaimedTurn(cfg)},
		{"GET /api/assistant/threads/{threadId}/status", true, assistant.ThreadStatus(cfg)},
		{"POST /api/assistant/threads/{threadId}/operation", true, assistant.ThreadOperation(cfg)},
		{"DELETE /api/assistant/threads/{threadId}/operation", true, assistant.ThreadOperation(cfg)},
		{"GET /api/assistant/turns/{turnId}/snapshot", true, assistant.TurnSnapshot(cfg)},
		{"GET /api/system/models/pricing", true, system.Pricing()},
		{"GET /api/system/depth-env", true, system.DepthEnv(cfg)},
		{"POST /api/system/config", true, system.ConfigPost(cfg)},
		{"POST /api/system/models/fetch", true, system.ModelFetch(cfg)},
		{"GET /api/system/proxy-image", false, system.ProxyImage(cfg)},
		{"GET /api/system/proxy-video", false, system.ProxyVideo(cfg)},
		{"GET /api/catalog/skills", true, catalog.Skills(cfg)},
		{"GET /api/catalog/category-skills", true, catalog.CategorySkills(cfg)},
		{"POST /api/catalog/category-skills", true, catalog.CategorySkills(cfg)},
		{"POST /api/catalog/skills", true, catalog.Skills(cfg)},
		{"PUT /api/catalog/skills", true, catalog.Skills(cfg)},
		{"DELETE /api/catalog/skills", true, catalog.Skills(cfg)},
		{"POST /api/catalog/styles", true, catalog.CreateStyle(cfg)},
		{"DELETE /api/catalog/styles", true, catalog.DeleteStyle(cfg)},
		{"POST /api/catalog/styles/extract", true, catalog.ExtractStyle(cfg)},
		{"POST /api/catalog/collect", true, catalog.Collect(cfg)},
		{"GET /api/sales/scripts", true, sales.Scripts(cfg)},
		{"DELETE /api/sales/scripts/{id}", true, sales.ScriptByID(cfg)},
		{"GET /api/sales/studio-assets", true, sales.StudioAssets(cfg)},
		{"PATCH /api/sales/studio-sounds/{id}", true, sales.StudioSoundByID(cfg)},
		{"DELETE /api/sales/studio-sounds/{id}", true, sales.StudioSoundByID(cfg)},
		{"GET /api/sales/bgm/{id}", false, sales.BuiltinBgmAudio()},
		{"POST /api/assets/storage/upload", true, assets.Upload(cfg)},
		{"POST /api/assets/storage/test", true, assets.TestStorage(cfg)},
		{"POST /api/assets/storage/migrate", true, assets.Migrate(cfg)},
		{"GET /api/assets/tasks", true, assets.Tasks(cfg)},
		{"DELETE /api/assets/tasks", true, assets.DeleteTasks(cfg)},
		{"POST /api/catalog/assets/reviews", true, library.ReviewsPost(cfg)},
		{"GET /api/catalog/assets/library", true, library.Get(cfg)},
		{"POST /api/catalog/assets/library", true, library.Post(cfg)},
		{"PUT /api/catalog/assets/library", true, library.Put(cfg)},
		{"DELETE /api/catalog/assets/library", true, library.Delete(cfg)},
		{"GET /api/catalog/assets/deconstruct/jobs", true, library.DeconstructJobs(cfg)},
		{"POST /api/catalog/assets/deconstruct/jobs", true, library.DeconstructJobsPost(cfg)},
		{"POST /api/catalog/assets/deconstruct", true, library.Deconstruct(cfg)},
		{"POST /api/generate/upload-ref", true, generate.UploadRef(cfg)},
		{"POST /api/generate/canvas-specialized", true, generate.CanvasSpecialized(cfg)},
		{"GET /api/generate/canvas-specialized", true, generate.CanvasSpecialized(cfg)},
		{"POST /api/generate/canvas-text", true, generate.CanvasText(cfg)},
		{"GET /api/generate/canvas-text", true, generate.CanvasText(cfg)},
		{"POST /api/generate/image", true, generate.Image(cfg)},
		{"GET /api/generate/image", true, generate.Image(cfg)},
		{"POST /api/generate/video", true, generate.Video(cfg)},
		{"GET /api/generate/video", true, generate.Video(cfg)},
		{"POST /api/generate/video/bind", true, generate.VideoBind(cfg)},
		{"POST /api/generate/video/silent", true, generate.VideoSilent(cfg)},
		{"POST /api/generate/seedance/precheck", true, generate.SeedancePrecheck(cfg)},
		{"POST /api/generate/audio", true, generate.Audio(cfg)},
		{"GET /api/generate/audio", true, generate.Audio(cfg)},
		{"POST /api/generate/depth-image", true, depth.DepthImage(cfg)},
		{"POST /api/generate/depth-video", true, depth.DepthVideo(cfg)},
		{"GET /api/generate/depth-video", true, depth.DepthVideo(cfg)},
		{"GET /api/generate/depth-image", true, depth.DepthImage(cfg)},
		{"POST /api/generate/export-zip", true, export.ExportZip(cfg)},
		{"GET /api/workspace/delivery-targets", true, delivery.Targets(cfg)},
		{"POST /api/workspace/deliver", true, delivery.Deliver(cfg)},
		{"GET /api/workspace/work-orders", true, delivery.WorkOrders(cfg)},
		{"POST /api/workspace/deliver-batch", true, delivery.DeliverBatch(cfg)},
	}
}

// NativePatterns lists Go-owned API routes for the OpenAPI contract test.
func NativePatterns() []string {
	patterns := make([]string, 0, len(nativeRoutes(config.Config{})))
	for _, route := range nativeRoutes(config.Config{}) {
		patterns = append(patterns, route.pattern)
	}
	return patterns
}

func New(cfg config.Config) http.Handler {
	mux := http.NewServeMux()
	for _, route := range nativeRoutes(cfg) {
		handler := route.handler
		if route.protected {
			handler = protect(cfg, handler)
			if !cfg.PublicWeb {
				handler = withPublicCatalog(cfg, route.pattern, route.handler, handler)
			}
		}
		mux.Handle(route.pattern, handler)
	}
	mux.Handle("/api/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, http.StatusNotFound, map[string]any{"success": false, "error": "接口不存在"})
	}))
	mux.Handle("/storage/", assets.Storage(cfg))
	if cfg.WebDistDir != "" {
		mux.Handle("/", staticHandler(cfg))
	}
	root := cfg.StorageRoot()
	return httpmiddleware.Observe(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mux.ServeHTTP(w, r.WithContext(storage.WithLocalRoot(r.Context(), root)))
	}))
}
