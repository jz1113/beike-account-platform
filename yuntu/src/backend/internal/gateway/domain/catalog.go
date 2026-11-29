// Package domain defines model metadata independent of transports and storage.
package domain

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
)

type Model struct {
	ID                    string   `json:"id"`
	Capability            string   `json:"capability"`
	Vendor                string   `json:"vendor"`
	Name                  string   `json:"name"`
	ShortName             string   `json:"shortName"`
	Adapter               string   `json:"adapter"`
	Docs                  string   `json:"docs"`
	Badge                 string   `json:"badge,omitempty"`
	Description           string   `json:"description,omitempty"`
	IsPrimary             bool     `json:"isPrimary,omitempty"`
	IsThinking            bool     `json:"isThinking,omitempty"`
	SupportedQualities    []string `json:"supportedQualities,omitempty"`
	DefaultSize           string   `json:"defaultSize,omitempty"`
	SupportEdits          bool     `json:"supportEdits,omitempty"`
	SupportedDurations    []int    `json:"supportedDurations,omitempty"`
	SupportedResolutions  []string `json:"supportedResolutions,omitempty"`
	SupportedAspectRatios []string `json:"supportedAspectRatios,omitempty"`
	AudioSupport          string   `json:"audioSupport,omitempty"`
}

type VoicePreset struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Modality     string `json:"modality"`
	Vendor       string `json:"vendor"`
	ModelID      string `json:"modelId"`
	IsInfrequent bool   `json:"isInfrequent"`
	IsDefault    bool   `json:"isDefault,omitempty"`
}

type SelectionRule struct {
	Profile string `json:"profile"`
	Pattern string `json:"pattern"`
}

type Catalog struct {
	RetiredVideoModels      []string          `json:"retiredVideoModels"`
	RetiredImageModels      []string          `json:"retiredImageModels"`
	RetiredMultimodalModels []string          `json:"retiredMultimodalModels"`
	SubmissionAliases       map[string]string `json:"submissionAliases"`
	Models                  []Model           `json:"models"`
	Aliases                 map[string]string `json:"aliases"`
	Voice                   []VoicePreset     `json:"voice"`
	SelectionRules          []SelectionRule   `json:"selectionRules"`
}

func ParseCatalog(raw []byte) (Catalog, error) {
	var catalog Catalog
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&catalog); err != nil {
		return Catalog{}, fmt.Errorf("model catalog schema: %w", err)
	}
	if decoder.Decode(new(any)) != io.EOF {
		return Catalog{}, fmt.Errorf("model catalog has trailing content")
	}
	if len(catalog.Models) == 0 {
		return Catalog{}, fmt.Errorf("model catalog is empty")
	}
	seen := make(map[string]bool, len(catalog.Models))
	retired := make(map[string]bool, len(catalog.RetiredMultimodalModels)+len(catalog.RetiredImageModels)+len(catalog.RetiredVideoModels))
	modelIDPattern := regexp.MustCompile(`^[a-z0-9]+[a-z0-9._-]*$`)
	for _, id := range slices.Concat(catalog.RetiredMultimodalModels, catalog.RetiredImageModels, catalog.RetiredVideoModels) {
		if !modelIDPattern.MatchString(id) || retired[id] {
			return Catalog{}, fmt.Errorf("invalid or duplicate retired model %q", id)
		}
		retired[id] = true
	}
	for _, model := range catalog.Models {
		id := strings.ToLower(model.ID)
		if id == "" || seen[id] || model.Name == "" || model.ShortName == "" || model.Vendor == "" || model.Adapter == "" || model.Docs == "" {
			return Catalog{}, fmt.Errorf("invalid or duplicate catalog model %q", model.ID)
		}
		if model.Capability != "image" && model.Capability != "video" && model.Capability != "multimodal" {
			return Catalog{}, fmt.Errorf("invalid model capability %q", model.ID)
		}
		seen[id] = true
	}
	for alias, target := range catalog.Aliases {
		if alias == "" || !seen[strings.ToLower(target)] {
			return Catalog{}, fmt.Errorf("invalid model alias %q", alias)
		}
	}
	for _, voice := range catalog.Voice {
		if voice.ID == "" || voice.ModelID == "" || voice.Modality != "voice" || voice.Name == "" || voice.Vendor == "" {
			return Catalog{}, fmt.Errorf("invalid voice preset %q", voice.ID)
		}
	}
	for _, rule := range catalog.SelectionRules {
		if rule.Profile != "voice" && !seen[strings.ToLower(rule.Profile)] {
			return Catalog{}, fmt.Errorf("unknown selection profile %q", rule.Profile)
		}
		if _, err := regexp.Compile("(?i)^(?:" + rule.Pattern + ")$"); err != nil {
			return Catalog{}, fmt.Errorf("invalid selection rule %q: %w", rule.Profile, err)
		}
	}
	return catalog, nil
}
