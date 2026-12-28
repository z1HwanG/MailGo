package webapi

import (
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/z1HwanG/MailGo/internal/config"
)

func TestAdminUpdateUserRejectsInvalidQuotaBeforeUpdates(t *testing.T) {
	bodies := []string{
		`{"quota_mb":0}`,
		`{"quota_mb":-5}`,
		fmt.Sprintf(`{"quota_mb":%d}`, math.MaxInt64/(1024*1024)+1),
		`{"quota_mb":9223372036854775807,"status":"disabled"}`,
	}
	for _, body := range bodies {
		// nil db: reaching any user update would panic instead of returning 400.
		s := &Server{cfg: config.Config{AdminToken: "tok"}}
		req := httptest.NewRequest(http.MethodPatch, "/api/admin/users/a@example.com", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer tok")
		req.SetPathValue("email", "a@example.com")
		rec := httptest.NewRecorder()
		s.adminUpdateUser(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("body %s: status = %d, want 400", body, rec.Code)
		}
	}
}

func TestValidQuotaMB(t *testing.T) {
	maxMB := int64(math.MaxInt64 / (1024 * 1024))
	for _, tc := range []struct {
		in   int64
		want bool
	}{
		{1, true}, {1024, true}, {maxMB, true},
		{0, false}, {-1, false}, {maxMB + 1, false},
	} {
		if got := validQuotaMB(tc.in); got != tc.want {
			t.Errorf("validQuotaMB(%d) = %v, want %v", tc.in, got, tc.want)
		}
	}
}
