package contract

import (
	"encoding/json"
	"micro_anime/api"
	"strings"
	"testing"
)

func TestOpenAPIPostOnlyAndEnvelopes(t *testing.T) {
	var spec struct {
		OpenAPI string `json:"openapi"`
		Paths   map[string]map[string]struct {
			RequestBody any            `json:"requestBody"`
			Responses   map[string]any `json:"responses"`
			Parameters  []any          `json:"parameters"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(api.OpenAPI, &spec); err != nil {
		t.Fatal(err)
	}
	if spec.OpenAPI != "3.0.3" || len(spec.Paths) != 84 {
		t.Fatal("expected 84 paths", len(spec.Paths))
	}
	businessCount := 0
	for path, methods := range spec.Paths {
		if strings.HasPrefix(path, "/api/") {
			businessCount++
			if len(methods) != 1 {
				t.Fatal(path)
			}
			op, ok := methods["post"]
			if !ok || op.RequestBody == nil || len(op.Parameters) != 0 || op.Responses["200"] == nil || op.Responses["500"] == nil {
				t.Fatal(path)
			}
		}
	}
	if businessCount != 81 {
		t.Fatal("expected 81 business operations", businessCount)
	}
}
