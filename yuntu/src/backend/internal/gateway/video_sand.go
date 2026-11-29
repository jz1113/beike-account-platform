package gateway

import (
	"encoding/json"
)

func SandVideoSettings(prompt, mode, ratio, resolution string, duration int, images, videos []string, input map[string]json.RawMessage) SandVideo {
	spec := SandVideo{
		Prompt: prompt, Mode: mode, Ratio: ratio, Resolution: resolution, Duration: duration,
		Images: images, Videos: videos, Audios: RawStringList(input["audios"]), PreservePrompt: RawBool(input, "preserve_prompt"),
	}
	if audio, ok := RawBoolPresent(input, "audio"); ok {
		spec.Audio = &audio
	}
	if input["seed"] != nil {
		seed := int64(RawNumber(input, "seed"))
		spec.Seed = &seed
	}
	return spec
}
