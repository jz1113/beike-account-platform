package client

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"beike.local/cloud/src/backend/internal/gateway/domain"
)

func TestCatalogIsEmbeddedValidatedAndIsolated(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "shared", "data", "modelCatalog.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(source, catalogJSON) {
		t.Fatal("embedded catalog has drifted from shared source")
	}
	first := Catalog()
	if len(first.Models) != 38 || len(first.Voice) != 0 || len(first.Aliases) == 0 {
		t.Fatal("catalog entries lost")
	}
	first.Models[0].Name = "mutated"
	first.Aliases["h3"] = "mutated"
	first.RetiredImageModels[0] = "mutated"
	if Catalog().Models[0].Name == "mutated" || Catalog().Aliases["h3"] == "mutated" || Catalog().RetiredImageModels[0] == "mutated" {
		t.Fatal("caller can corrupt shared catalog")
	}
	if _, err := domain.ParseCatalog([]byte(`{"models":[]}`)); err == nil {
		t.Fatal("empty catalog accepted")
	}
	if _, err := domain.ParseCatalog(append(source, []byte(` {}`)...)); err == nil {
		t.Fatal("trailing JSON accepted")
	}
}
