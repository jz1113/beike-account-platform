package catalog

import (
	"context"
	"encoding/json"

	learning "beike.local/cloud/src/backend/internal/platform/database/learning"
)

var errCategoryScope = learning.ErrScope

func (s catalogStore) loadCategoryDataset(ctx context.Context, workspace, folder string) (categoryDataset, error) {
	return learning.LoadDataset(ctx, s.db, workspace, folder)
}

func (s catalogStore) readCategoryScope(ctx context.Context, workspace, folder string) (categoryScope, error) {
	return learning.ReadScope(ctx, s.db, workspace, folder)
}

func (s catalogStore) categoryVersions(ctx context.Context, workspace, folder string) ([]categoryVersion, error) {
	return learning.Versions(ctx, s.db, workspace, folder)
}

func (s catalogStore) readCategoryVersion(ctx context.Context, workspace, folder, id string) (categoryVersion, error) {
	return learning.ReadVersion(ctx, s.db, workspace, folder, id)
}

func (s catalogStore) categoryFeedbacks(ctx context.Context, workspace, folder string) ([]categoryFeedback, error) {
	return learning.Feedbacks(ctx, s.db, workspace, folder)
}

func (s catalogStore) categoryEvents(ctx context.Context, workspace, folder string) ([]learning.Event, error) {
	return learning.Events(ctx, s.db, workspace, folder)
}

func (s catalogStore) readCategoryMemory(ctx context.Context, workspace, folder string, dataset categoryDataset) (categoryMemory, error) {
	return learning.ReadMemory(ctx, s.db, workspace, folder, dataset)
}

func (s catalogStore) readCategoryFolder(ctx context.Context, workspace, folder string) (categoryFolder, error) {
	return learning.ReadFolder(ctx, s.db, workspace, folder)
}

func (s catalogStore) editCategoryVersion(ctx context.Context, workspace, folder, version, content, summary string, revision int) (string, error) {
	return learning.EditVersion(ctx, s.db, workspace, folder, version, content, summary, revision)
}

func (s catalogStore) changeCategoryMemory(ctx context.Context, workspace, folder, action, id, kind, content string, revision int) error {
	return learning.ChangeMemory(ctx, s.db, workspace, folder, action, id, kind, content, revision)
}

func (s catalogStore) configureCategoryScope(ctx context.Context, workspace, folder string, revision, min int, analyze, publish bool) error {
	return learning.Configure(ctx, s.db, workspace, folder, revision, min, analyze, publish)
}

func (s catalogStore) switchCategoryVersion(ctx context.Context, workspace, folder, action, versionID string, revision int) error {
	return learning.Switch(ctx, s.db, workspace, folder, action, versionID, revision)
}

func (s catalogStore) beginCategoryRun(ctx context.Context, workspace, folder, fingerprint string, force bool) (string, error) {
	return learning.BeginRun(ctx, s.db, workspace, folder, fingerprint, force)
}

func (s catalogStore) finishCategoryRun(ctx context.Context, workspace, folder, token, message string) error {
	return learning.FinishRun(ctx, s.db, workspace, folder, token, message)
}

func (s catalogStore) logCategoryRun(ctx context.Context, workspace, folder, version, kind, detail string) error {
	return learning.Log(ctx, s.db, workspace, folder, version, kind, detail)
}

func (s catalogStore) saveCategoryRoles(ctx context.Context, workspace, folder string, samples []categorySample) error {
	return learning.SaveRoles(ctx, s.db, workspace, folder, samples)
}

func (s catalogStore) saveCategoryObservation(ctx context.Context, workspace, folder, model string, sample categorySample, raw json.RawMessage) error {
	return learning.SaveObservation(ctx, s.db, workspace, folder, model, sample, raw)
}

func (s catalogStore) updateCategoryProgress(ctx context.Context, workspace, folder, token string, count int) error {
	return learning.Progress(ctx, s.db, workspace, folder, token, count)
}

func (s catalogStore) categoryNotes(ctx context.Context, workspace, folder string) ([]learning.Note, error) {
	return learning.Notes(ctx, s.db, workspace, folder)
}

func (s catalogStore) saveCategoryVersion(ctx context.Context, workspace, folder, token string, version categoryVersion) (string, error) {
	return learning.SaveVersion(ctx, s.db, workspace, folder, token, version)
}
