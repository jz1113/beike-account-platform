package sales

import (
	"context"

	dbsales "beike.local/cloud/src/backend/internal/platform/database/sales"
)

type storedReferenceScript = dbsales.ReferenceScript

type scriptReadFilter = dbsales.ReferenceScriptFilter

var errReferenceScriptScan = dbsales.ErrReferenceScriptScan

func (s salesStore) referenceScripts(ctx context.Context, filter scriptReadFilter) ([]storedReferenceScript, error) {
	items, err := dbsales.ReferenceScripts(ctx, s.db, filter)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		discardSourcePreviewLinks(item.Script)
	}
	return items, nil
}

func (s salesStore) deleteReferenceScript(ctx context.Context, workspace, id string) (bool, error) {
	return dbsales.DeleteReferenceScript(ctx, s.db, workspace, id)
}

func discardSourcePreviewLinks(script map[string]any) {
	shots, _ := script["shots"].([]any)
	for _, rawShot := range shots {
		shot, _ := rawShot.(map[string]any)
		beats, _ := shot["beats"].([]any)
		for _, rawBeat := range beats {
			beat, _ := rawBeat.(map[string]any)
			delete(beat, "previewFrameUrl")
		}
	}
}
