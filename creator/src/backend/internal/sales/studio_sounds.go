package sales

import (
	"beike.local/cloud/src/backend/internal/platform/media"

	"context"
	"encoding/json"
	"os"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/network"
)

type studioSoundReply func(int, map[string]any)

type studioSoundMutation struct {
	SoundType   string   `json:"soundType"`
	Name        string   `json:"name"`
	Title       string   `json:"title"`
	Description *string  `json:"description"`
	PromptText  *string  `json:"promptText"`
	Gender      string   `json:"gender"`
	VoiceGroup  string   `json:"voiceGroup"`
	VoiceID     *string  `json:"voiceId"`
	AudioURL    string   `json:"audioUrl"`
	Tags        []string `json:"tags"`
	MoodTags    []string `json:"moodTags"`
	BPM         int      `json:"bpm"`
	DurationSec float64  `json:"durationSec"`
	License     string   `json:"license"`
}

func soundText(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}

var voiceGroupLabels = map[string]string{
	"male": "青年男", "female": "青年女", "middle_male": "中年男", "middle_female": "中年女",
	"senior_male": "老年男", "senior_female": "老年女", "child_male": "幼年男", "child_female": "幼年女",
}

func voiceGroupGender(group string) string {
	if group == "male" || strings.HasSuffix(group, "_male") {
		return "male"
	}
	return "female"
}

func normalizeVoiceGroup(gender, group string, tags []string, name, prompt string) string {
	group = strings.TrimSpace(group)
	if _, ok := voiceGroupLabels[group]; ok {
		return group
	}
	text := strings.Join(tags, " ") + " " + name + " " + prompt
	if gender != "male" && gender != "female" {
		gender = "female"
		if strings.Contains(text, "男") || strings.Contains(text, "爷爷") {
			gender = "male"
		}
	}
	if group == "senior" || group == "child" {
		return group + "_" + gender
	}
	for _, tag := range tags {
		for key, label := range voiceGroupLabels {
			if strings.TrimSpace(tag) == label {
				return key
			}
		}
	}
	for _, item := range []struct {
		age   string
		words []string
	}{
		{"child", []string{"幼年", "儿童", "童声", "小孩", "男孩", "女孩", "少儿"}},
		{"senior", []string{"老年", "老人", "长者", "爷爷", "奶奶", "银发"}},
		{"middle", []string{"中年"}},
	} {
		for _, word := range item.words {
			if strings.Contains(text, word) {
				return item.age + "_" + gender
			}
		}
	}
	return gender
}

func mergeVoiceTags(group string, tags []string) []string {
	label := voiceGroupLabels[group]
	out := []string{label}
	seen := map[string]bool{label: true, "男声": true, "女声": true, "老年": true, "儿童": true}
	for _, category := range voiceGroupLabels {
		seen[category] = true
	}
	for _, raw := range tags {
		trimmed := strings.TrimSpace(raw)
		if trimmed != "" && !seen[trimmed] {
			seen[trimmed] = true
			out = append(out, trimmed)
		}
	}
	return out
}

// Both sound kinds share one delete endpoint. Roll back if either write fails.
func deleteStudioSound(ctx context.Context, reply studioSoundReply, store salesStore, workspace, id string) {
	candidates, removed, err := store.deleteStudioSound(ctx, workspace, id)
	if err != nil {
		writeStudioSoundMutation(reply, studioSoundWrite{}, err)
		return
	}
	if !removed {
		writeStudioSoundReadError(reply, errSalesRecordNotFound, "声音")
		return
	}
	cleanupUnusedStudioAudio(ctx, store, workspace, candidates)
	reply(200, map[string]any{"success": true})
}

// 删除已提交删除的本地工作室音频；若仍有其他资产引用相同文件则保留。
func cleanupUnusedStudioAudio(ctx context.Context, store salesStore, workspace string, candidates []string) {
	seen := map[string]struct{}{}
	for _, raw := range candidates {
		filePath, err := media.WorkspaceAudioFile(ctx, strings.TrimSpace(raw), workspace)
		if err != nil || filePath == "" {
			continue
		}
		if _, dup := seen[filePath]; dup {
			continue
		}
		seen[filePath] = struct{}{}
		if store.isStudioAudioFileReferenced(ctx, workspace, filePath) {
			continue
		}
		_ = os.Remove(filePath)
	}
}

func writeStudioSoundReadError(reply studioSoundReply, err error, kind string) {
	status, message := 500, "读取声音资产失败，请重试"
	if err == errSalesRecordNotFound {
		status, message = 404, kind+"资产不存在"
	}
	reply(status, map[string]any{"success": false, "error": message})
}

func writeStudioSoundMutation(reply studioSoundReply, result studioSoundWrite, err error) {
	if err != nil {
		reply(500, map[string]any{"success": false, "error": "保存声音资产变更失败，请重试"})
		return
	}
	affected, err := result.affected()
	if err != nil {
		writeStudioSoundReadError(reply, err, "声音")
		return
	}
	if affected == 0 {
		writeStudioSoundReadError(reply, errSalesRecordNotFound, "声音")
		return
	}
	reply(200, map[string]any{"success": true})
}

func updateStudioSound(cfg config.Config, ctx context.Context, reply studioSoundReply, store salesStore, workspace, id string, body studioSoundMutation) {
	if strings.HasPrefix(id, "bgm_") || strings.TrimSpace(body.SoundType) == "bgm" {
		curName, raw, err := store.readStudioBgmPreset(ctx, workspace, id)
		if err != nil {
			writeStudioSoundReadError(reply, err, "BGM")
			return
		}
		var soundCfg map[string]any
		_ = json.Unmarshal([]byte(raw), &soundCfg)
		if soundCfg == nil {
			soundCfg = map[string]any{}
		}
		title := strings.TrimSpace(body.Title)
		if title == "" {
			title = strings.TrimSpace(body.Name)
		}
		if title == "" {
			title = curName
		}
		if body.Description != nil || body.PromptText != nil {
			desc := soundText(body.Description)
			if body.Description == nil {
				desc = soundText(body.PromptText)
			}
			soundCfg["description"] = desc
		}
		if body.MoodTags != nil || body.Tags != nil {
			tags := body.MoodTags
			if tags == nil {
				tags = body.Tags
			}
			soundCfg["moodTags"] = tags
		}
		if body.BPM >= 30 && body.BPM <= 240 {
			soundCfg["bpm"] = body.BPM
		}
		if nextAudio := strings.TrimSpace(body.AudioURL); nextAudio != "" {
			_, _, cleanup, err := resolveValidatedStudioAudio(ctx, cfg, workspace, nextAudio, "BGM 音频", network.SafeClient())
			cleanup()
			if err != nil {
				reply(400, map[string]any{"success": false, "error": err.Error()})
				return
			}
			soundCfg["audioUrl"] = nextAudio
		}
		updatedRaw, _ := json.Marshal(soundCfg)
		now := time.Now().UTC().Format(time.RFC3339)
		result, err := store.updateStudioBgm(ctx, workspace, id, title, string(updatedRaw), now)
		writeStudioSoundMutation(reply, result, err)
		return
	}
	current, err := store.readStudioVoice(ctx, workspace, id)
	if err != nil {
		writeStudioSoundReadError(reply, err, "人声")
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		name = strings.TrimSpace(body.Title)
	}
	if name == "" {
		name = current.Name
	}
	var existingTags []string
	_ = json.Unmarshal([]byte(current.Tags), &existingTags)
	inputTags := body.Tags
	if inputTags == nil {
		inputTags = existingTags
	}
	prompt := current.Prompt
	if body.PromptText != nil {
		prompt = soundText(body.PromptText)
	} else if body.Description != nil {
		prompt = soundText(body.Description)
	}
	inputGender := strings.TrimSpace(body.Gender)
	if inputGender == "" {
		inputGender = current.Gender
	}
	group := normalizeVoiceGroup(inputGender, body.VoiceGroup, inputTags, name, prompt)
	gender := voiceGroupGender(group)
	tags := mergeVoiceTags(group, inputTags)
	tagsJSON, _ := json.Marshal(tags)
	audio := strings.TrimSpace(body.AudioURL)
	discard := func() {}
	if audio == "" {
		audio = current.Audio
	} else {
		var err error
		audio, discard, err = prepareStudioVoiceSample(ctx, cfg, workspace, audio, network.SafeClient())
		if err != nil {
			reply(400, map[string]any{"success": false, "error": err.Error()})
			return
		}
	}
	saved := false
	defer func() {
		if !saved {
			discard()
		}
	}()
	voiceID := current.VoiceID
	if body.VoiceID != nil {
		voiceID = soundText(body.VoiceID)
	}
	result, err := store.updateStudioVoice(ctx, workspace, id, studioVoiceRow{
		Name: name, Audio: audio, Prompt: prompt, VoiceID: voiceID, Gender: gender, Tags: string(tagsJSON),
	})
	if err == nil {
		affected, affectedErr := result.affected()
		saved = affectedErr == nil && affected > 0
	}
	writeStudioSoundMutation(reply, result, err)
}
