package apperror

import (
	"errors"
	"fmt"
	"testing"
)

func TestCatalogMapping(t *testing.T) {
	codes := []Code{"00", "DNF", "IVP", "MFP", "AID", "ENF", "QNA", "SNA", "AC1", "AC2", "AC3", "AC4", "RD1", "DB1", "AUT", "FBD", "RLM", "ISE", "MP1", "MP2", "MP3"}
	seen := map[Code]bool{}
	for _, code := range codes {
		if seen[code] {
			t.Fatal("duplicate code", code)
		}
		seen[code] = true
		got := Map(fmt.Errorf("wrapped: %w", New(code, errors.New("private secret"))))
		if got.Code != code || got.Message == "" || got.Message == "private secret" {
			t.Fatalf("mapping %s: %+v", code, got)
		}
		want := 200
		if code == "ISE" {
			want = 500
		}
		if got.HTTPStatus != want {
			t.Fatal(code, got.HTTPStatus)
		}
		if !errors.Is(New(code, nil), New(code, nil)) {
			t.Fatal("errors.Is", code)
		}
	}
	if Map(errors.New("unknown")).Code != InternalError || Map(New("UNKNOWN", nil)).Code != InternalError {
		t.Fatal("unknown must be internal")
	}
	if Map(nil).Code != Success {
		t.Fatal("nil must succeed")
	}
}
