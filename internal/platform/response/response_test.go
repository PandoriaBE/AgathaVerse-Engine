package response

import (
	"encoding/json"
	"github.com/gin-gonic/gin"
	"micro_anime/internal/platform/apperror"
	"net/http/httptest"
	"testing"
)

func TestEnvelope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, code := range []apperror.Code{apperror.Success, apperror.DataNotFound, apperror.InternalError} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		if code == apperror.Success {
			Success(c, map[string]string{"animeId": "20"})
		} else {
			Fail(c, code)
		}
		var out map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if len(out) != 3 || out["responseCode"] != string(code) || out["responseMessage"] == "" {
			t.Fatal(out)
		}
		if code != apperror.Success && out["responseData"] != nil {
			t.Fatal(out)
		}
		want := 200
		if code == apperror.InternalError {
			want = 500
		}
		if w.Code != want {
			t.Fatal(w.Code)
		}
	}
}
