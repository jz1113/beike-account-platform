package gateway

func ReplaceVideoAudioReferences(body map[string]any, family string, refs []string) {
	if len(refs) == 0 {
		return
	}
	index := 0
	switch family {
	case "fal-video":
		if _, usesAudioURLs := body["audio_urls"]; usesAudioURLs {
			body["audio_urls"] = refs
		} else {
			body["reference_audio_urls"] = refs
		}
	case "vidu":
		body["sounds"] = refs
	case "seedance", "minimax":
		content, _ := body["content"].([]map[string]any)
		for _, item := range content {
			if item["type"] == "audio_url" && index < len(refs) {
				item["audio_url"] = map[string]string{"url": refs[index]}
				index++
			}
		}
	case "wan":
		input, _ := body["input"].(map[string]any)
		media, _ := input["media"].([]map[string]string)
		for _, item := range media {
			if item["type"] == "reference_audio" && index < len(refs) {
				item["url"] = refs[index]
				index++
			}
		}
	}
}

func attachVideoAudioReferences(body map[string]any, family string, audios []string) {
	if len(audios) == 0 {
		return
	}
	switch family {
	case "vidu":
		body["sounds"] = audios
		body["audio"] = true
	case "seedance", "minimax":
		content, _ := body["content"].([]map[string]any)
		for _, ref := range audios {
			content = append(content, map[string]any{"type": "audio_url", "audio_url": map[string]string{"url": ref}, "role": "reference_audio"})
		}
		body["content"] = content
	case "wan":
		input, _ := body["input"].(map[string]any)
		media, _ := input["media"].([]map[string]string)
		for _, ref := range audios {
			media = append(media, map[string]string{"type": "reference_audio", "url": ref})
		}
		input["media"] = media
	}
}
