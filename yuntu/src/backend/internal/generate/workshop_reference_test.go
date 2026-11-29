package generate

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestWorkshopImageReferenceOrderMatchesPromptNumbers(t *testing.T) {
	payload := map[string]json.RawMessage{}
	for key, value := range map[string]any{"productImageUrl": "p1", "referenceImageUrl": "p1", "productReferenceImages": []string{"p1", "p2"}, "compositionReferenceImages": []string{"s1", "s1"}, "anchorFaceImageUrl": "face"} {
		payload[key], _ = json.Marshal(value)
	}
	if got := imageReferences(payload); !reflect.DeepEqual(got, []string{"p1", "p2", "s1", "s1", "face"}) {
		t.Fatalf("reference order %v", got)
	}
	if referenceCount(payload) != 5 {
		t.Fatal("model limit check must include composition slots")
	}
}
