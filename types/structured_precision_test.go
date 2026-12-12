package types

import (
	"encoding/json"
	"testing"
)

func TestStructuredResponsePrecisionReplay(t *testing.T) {
	t.Parallel()
	const wire = `{"id":"reply","data":{"id":9007199254740993,"safe":42,"list":[9007199254740995]},"raw":"retained","metadata":{"score":0.5}}`
	var response StructuredResponse
	for i := 0; i < 3; i++ {
		data := []byte(wire)
		if i > 0 {
			var err error
			data, err = json.Marshal(response)
			if err != nil {
				t.Fatal(err)
			}
		}
		if err := json.Unmarshal(data, &response); err != nil {
			t.Fatal(err)
		}
		var result struct {
			ID   int64   `json:"id"`
			List []int64 `json:"list"`
		}
		if err := response.ContentAs(&result); err != nil {
			t.Fatal(err)
		}
		if result.ID != 9007199254740993 || len(result.List) != 1 || result.List[0] != 9007199254740995 {
			t.Fatalf("replay %d rounded result: %+v", i, result)
		}
		if response.Data.(map[string]any)["safe"] != float64(42) || response.Metadata["score"] != 0.5 || response.ID != "reply" || response.Raw != "retained" {
			t.Fatalf("replay compatibility changed: %+v", response)
		}
	}
	if err := json.Unmarshal([]byte(wire+`{}`), &response); err == nil {
		t.Fatal("accepted trailing JSON")
	}
}
