package gateway

import (
	"encoding/json"
	"strconv"
	"strings"
)

func submitMetasoImage(req ImageRequest) (ImageSubmitResult, error) {
	if len(req.Refs) > MetasoImageMaxRefs {
		return ImageSubmitResult{}, MediaPrepareError{"秘塔海螺生图最多支持 3 张参考图"}
	}
	refs := make([]string, 0, len(req.Refs))
	for index, ref := range req.Refs {
		if strings.HasPrefix(ref, "mm_file://") && len(ref) > len("mm_file://") {
			refs = append(refs, ref)
			continue
		}
		value, err := DashscopeImageRef(req.context(), ref, index, req.Workspace, req.Production)
		if err != nil {
			return ImageSubmitResult{}, err
		}
		if value != "" {
			refs = append(refs, value)
		}
	}
	size := strings.ToLower(strings.TrimSpace(req.Size))
	if _, _, ok := parsePixelSize(size); !ok {
		aspect := req.AspectRatio
		if _, _, ok := parseColonPair(size); ok {
			aspect = size
		}
		w, h := dashscopeTierSize(dashscopeNearestRatio(aspect), dashscopeQualityTier(req.Quality))
		size = strconv.Itoa(w) + "x" + strconv.Itoa(h)
	}
	input := MetasoImageRequest{
		Key: req.APIKey, OperationID: req.OperationID, Prompt: req.Prompt, Size: size, References: refs,
	}
	status, raw, err := input.Submit(req.context())
	data := map[string]any{}
	_ = json.Unmarshal(raw, &data)
	return ImageSubmitResult{Status: status, Data: data, TaskID: FirstString(data, "task_id"),
		Adapted: imageAdapted{Family: ImageModelFamily(req.Model), ModelID: req.Model,
			Size: size, Endpoint: MetasoImageSubmitPath, useEdits: len(refs) > 0}}, err
}

func pollMetasoImage(req ImagePollRequest) (MediaPollResult, map[string]any, bool) {
	status, raw, err := QueryMetasoImage(req.context(), req.APIKey, req.TaskID)
	var data map[string]any
	if err != nil || status < 200 || status >= 300 || json.Unmarshal(raw, &data) != nil {
		return MediaPollResult{}, nil, false
	}
	task, _ := data["task"].(map[string]any)
	if id := FirstString(task, "id"); id == "" || id != req.TaskID {
		return MediaPollResult{}, nil, false
	}
	content, _ := task["content"].(map[string]any)
	task["url"] = FirstString(content, "url")
	parsed, ok := ParseImagePoll(task)
	return parsed, data, ok
}
