package gateway

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

func submitMoarkImage(req ImageRequest) (ImageSubmitResult, error) {
	if utf8.RuneCountInString(req.Prompt) > 2000 {
		return ImageSubmitResult{}, MediaPrepareError{"模力方舟生图提示词最多支持 2000 个字符"}
	}
	if len(req.Refs) > 1 {
		return ImageSubmitResult{}, MediaPrepareError{"模力方舟图像编辑接口支持一张参考图"}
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
	edit := len(req.Refs) > 0
	path := MoarkImagePath(edit)
	endpoint := NormalizeGatewayBaseURL(req.Base) + path
	body := map[string]any{"model": MoarkImageModel, "prompt": req.Prompt, "size": size}
	var status int
	var raw []byte
	var err error
	if edit {
		body["image"] = req.Refs
		status, raw, err = postImageEdit(req.context(), endpoint, req.APIKey, body, req.Workspace, req.Production, 180*time.Second)
	} else {
		body["response_format"] = "url"
		status, raw, err = PostModel(req.context(), http.MethodPost, endpoint, req.APIKey, body, 180*time.Second)
	}
	data := map[string]any{}
	_ = json.Unmarshal(raw, &data)
	task, direct := imageOutcome(data)
	return ImageSubmitResult{Status: status, Data: data, TaskID: task, Direct: direct,
		Adapted: imageAdapted{Family: ImageModelFamily(req.Model), ModelID: req.Model, Size: size, Endpoint: path, useEdits: edit}}, err
}

func pollMoarkImage(req ImagePollRequest) (MediaPollResult, map[string]any, bool) {
	endpoint := NormalizeGatewayBaseURL(req.Base) + strings.ReplaceAll(MoarkTaskPath, "{taskId}", url.PathEscape(req.TaskID))
	status, raw, err := PostModel(req.context(), http.MethodGet, endpoint, req.APIKey, nil, 5*time.Second)
	var data map[string]any
	if err != nil || status < 200 || status >= 300 || json.Unmarshal(raw, &data) != nil || FirstString(data, "task_id") != req.TaskID {
		return MediaPollResult{}, nil, false
	}
	if output, ok := data["output"].(map[string]any); ok {
		if file := FirstString(output, "file_url"); file != "" {
			output["url"] = file
		}
	}
	parsed, ok := ParseImagePoll(data)
	return parsed, data, ok
}
