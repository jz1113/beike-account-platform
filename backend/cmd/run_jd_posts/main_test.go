package main

import "testing"

func TestShouldExitAfterPrep(t *testing.T) {
	tests := []struct {
		name            string
		importAssetsDir string
		purgeAssets     bool
		purgeContents   bool
		purgeNonGrid    bool
		runAiFilter     bool
		refilterAcc     bool
		ensureMultiview bool
		skipPosts       bool
		skuPoolID       int64
		fillAllSlots    bool
		visitedFlags    map[string]bool
		wantExit        bool
	}{
		{
			name:            "only import-assets-dir with default fillAllSlots=true must exit",
			importAssetsDir: "/tmp/assets",
			fillAllSlots:    true,
			visitedFlags:    map[string]bool{"import-assets-dir": true},
			wantExit:        true,
		},
		{
			name:         "only purge-assets with default fillAllSlots=true must exit",
			purgeAssets:  true,
			fillAllSlots: true,
			visitedFlags: map[string]bool{"purge-assets": true},
			wantExit:     true,
		},
		{
			name:          "only purge-contents with default fillAllSlots=true must exit",
			purgeContents: true,
			fillAllSlots:  true,
			visitedFlags:  map[string]bool{"purge-contents": true},
			wantExit:      true,
		},
		{
			name:         "only purge-non-grid with default fillAllSlots=true must exit",
			purgeNonGrid: true,
			fillAllSlots: true,
			visitedFlags: map[string]bool{"purge-non-grid": true},
			wantExit:     true,
		},
		{
			name:            "import-assets-dir with explicit fill-all-slots=true continues to posts",
			importAssetsDir: "/tmp/assets",
			fillAllSlots:    true,
			visitedFlags:    map[string]bool{"import-assets-dir": true, "fill-all-slots": true},
			wantExit:        false,
		},
		{
			name:            "import-assets-dir with explicit fill-all-slots=false exits",
			importAssetsDir: "/tmp/assets",
			fillAllSlots:    false,
			visitedFlags:    map[string]bool{"import-assets-dir": true, "fill-all-slots": true},
			wantExit:        true,
		},
		{
			name:            "import-assets-dir with explicit per-category-limit continues",
			importAssetsDir: "/tmp/assets",
			fillAllSlots:    true,
			visitedFlags:    map[string]bool{"import-assets-dir": true, "per-category-limit": true},
			wantExit:        false,
		},
		{
			name:            "import-assets-dir with explicit cat-l3 continues",
			importAssetsDir: "/tmp/assets",
			fillAllSlots:    true,
			visitedFlags:    map[string]bool{"import-assets-dir": true, "cat-l3": true},
			wantExit:        false,
		},
		{
			name:            "import-assets-dir with explicit id continues",
			importAssetsDir: "/tmp/assets",
			skuPoolID:       42,
			fillAllSlots:    true,
			visitedFlags:    map[string]bool{"import-assets-dir": true, "id": true},
			wantExit:        false,
		},
		{
			name:         "no prep flags continues to posts",
			fillAllSlots: true,
			visitedFlags: map[string]bool{},
			wantExit:     false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := shouldExitAfterPrep(
				tc.importAssetsDir,
				tc.purgeAssets, tc.purgeContents, tc.purgeNonGrid,
				tc.runAiFilter, tc.refilterAcc, tc.ensureMultiview, tc.skipPosts,
				tc.skuPoolID, tc.fillAllSlots, tc.visitedFlags,
			)
			if got != tc.wantExit {
				t.Fatalf("shouldExitAfterPrep() = %v, want %v", got, tc.wantExit)
			}
		})
	}
}
