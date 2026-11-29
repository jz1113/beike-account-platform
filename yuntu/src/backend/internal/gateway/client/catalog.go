// Package client provides model gateway infrastructure adapters.
package client

import (
	_ "embed"
	"maps"
	"slices"
	"strings"

	"beike.local/cloud/src/backend/internal/gateway/domain"
)

//go:embed modelCatalog.json
var catalogJSON []byte

var catalog = func() domain.Catalog {
	value, err := domain.ParseCatalog(catalogJSON)
	if err != nil {
		panic(err)
	} // Invalid generated data must fail before serving requests.
	return value
}()

// Catalog returns isolated collections; consumers cannot corrupt the shared seed.
// Runtime channel/pricing overrides remain in their existing repositories.
func Catalog() domain.Catalog {
	result := catalog
	result.Aliases = maps.Clone(catalog.Aliases)
	result.SubmissionAliases = maps.Clone(catalog.SubmissionAliases)
	result.Voice = slices.Clone(catalog.Voice)
	result.SelectionRules = slices.Clone(catalog.SelectionRules)
	result.RetiredVideoModels = slices.Clone(catalog.RetiredVideoModels)
	result.RetiredImageModels = slices.Clone(catalog.RetiredImageModels)
	result.RetiredMultimodalModels = slices.Clone(catalog.RetiredMultimodalModels)
	result.Models = slices.Clone(catalog.Models)
	for i := range result.Models {
		m := &result.Models[i]
		m.SupportedQualities = slices.Clone(m.SupportedQualities)
		m.SupportedDurations = slices.Clone(m.SupportedDurations)
		m.SupportedResolutions = slices.Clone(m.SupportedResolutions)
		m.SupportedAspectRatios = slices.Clone(m.SupportedAspectRatios)
	}
	return result
}

// IsRetiredModel matches retired model IDs, provider aliases and resolution-specific route variants.
func IsRetiredModel(id string) bool {
	normalized := strings.ToLower(strings.TrimSpace(id))
	route := normalized
	route = strings.TrimSuffix(strings.TrimSuffix(route, "/edit"), "/text-to-image")
	leaf := strings.TrimPrefix(route[strings.LastIndexAny(route, "/:")+1:], "net-")
	textModel := strings.TrimPrefix(leaf, "fal-vision-")
	if slices.Contains(catalog.RetiredMultimodalModels, textModel) ||
		slices.Contains(catalog.RetiredMultimodalModels, catalog.Aliases[textModel]) {
		return true
	}
	if slices.Contains(catalog.RetiredVideoModels, catalog.Aliases[normalized[strings.LastIndex(normalized, ":")+1:]]) {
		return true
	}
	videoModel := strings.TrimSuffix(leaf, "-2k")
	if videoModel == leaf {
		videoModel = strings.TrimSuffix(leaf, "-4k")
	}
	if slices.Contains(catalog.RetiredVideoModels, videoModel) ||
		slices.Contains(catalog.RetiredVideoModels, catalog.Aliases[videoModel]) {
		return true
	}
	for _, suffix := range []string{"-512px", "-1k", "-2k", "-4k", "-hd"} {
		if base, found := strings.CutSuffix(leaf, suffix); found {
			leaf = base
			break
		}
	}
	return slices.Contains(catalog.RetiredImageModels, leaf) ||
		slices.Contains(catalog.RetiredImageModels, catalog.Aliases[leaf])
}

func ModelIDs(capability string) []string {
	var ids []string
	for _, model := range catalog.Models {
		if model.Capability == capability {
			ids = append(ids, model.ID)
		}
	}
	return ids
}
