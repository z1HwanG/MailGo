package store

import (
	"errors"
	"testing"
)

func TestCheckInviteAccess(t *testing.T) {
	tests := []struct {
		name         string
		currentCode  string
		suppliedCode string
		limit        int
		used         int
		wantErr      error
	}{
		{name: "no invite configured", suppliedCode: "", limit: 0, used: 0},
		{name: "legacy code is unlimited", currentCode: "legacy", suppliedCode: "legacy", limit: 0, used: 99},
		{name: "wrong code", currentCode: "code", suppliedCode: "wrong", limit: 2, used: 0, wantErr: ErrInviteInvalid},
		{name: "last available use", currentCode: "code", suppliedCode: "code", limit: 2, used: 1},
		{name: "exhausted still checks code", currentCode: "code", suppliedCode: "code", limit: 2, used: 2, wantErr: ErrInviteExhausted},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := checkInviteAccess(tc.currentCode, tc.suppliedCode, tc.limit, tc.used)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("checkInviteAccess() error = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestInviteUsedAfterUpdatePreservesQuotaWhenOtherSettingsChange(t *testing.T) {
	if got := inviteUsedAfterUpdate("same-code", 3, "same-code"); got != 3 {
		t.Fatalf("unchanged invite usage = %d, want 3", got)
	}
	if got := inviteUsedAfterUpdate("old-code", 3, "new-code"); got != 0 {
		t.Fatalf("new invite usage = %d, want 0", got)
	}
	if got := inviteUsedAfterUpdate("old-code", 3, ""); got != 0 {
		t.Fatalf("cleared invite usage = %d, want 0", got)
	}
}

func TestGenerateDistinctInviteCodeRetriesActiveCodeCollision(t *testing.T) {
	candidates := []string{"current-code", "current-code", "new-code"}
	calls := 0
	code, err := generateDistinctInviteCode("current-code", func() (string, error) {
		candidate := candidates[calls]
		calls++
		return candidate, nil
	})
	if err != nil {
		t.Fatalf("generateDistinctInviteCode() error = %v", err)
	}
	if code != "new-code" {
		t.Fatalf("generateDistinctInviteCode() = %q, want %q", code, "new-code")
	}
	if calls != 3 {
		t.Fatalf("generator calls = %d, want 3", calls)
	}
}

func TestGenerateDistinctInviteCodeRejectsBlankAndReportsGeneratorError(t *testing.T) {
	code, err := generateDistinctInviteCode("current-code", func() (string, error) {
		return "  ", nil
	})
	if !errors.Is(err, ErrInviteCodeGeneration) || code != "" {
		t.Fatalf("generateDistinctInviteCode() = (%q, %v), want (\"\", %v)", code, err, ErrInviteCodeGeneration)
	}

	genErr := errors.New("random source unavailable")
	code, err = generateDistinctInviteCode("current-code", func() (string, error) {
		return "", genErr
	})
	if !errors.Is(err, genErr) || code != "" {
		t.Fatalf("generateDistinctInviteCode() = (%q, %v), want (\"\", %v)", code, err, genErr)
	}
}

func TestGenerateDistinctInviteCodeStopsAfterRepeatedCollisions(t *testing.T) {
	calls := 0
	code, err := generateDistinctInviteCode("current-code", func() (string, error) {
		calls++
		return "current-code", nil
	})
	if !errors.Is(err, ErrInviteCodeGeneration) || code != "" {
		t.Fatalf("generateDistinctInviteCode() = (%q, %v), want (\"\", %v)", code, err, ErrInviteCodeGeneration)
	}
	if calls != inviteCodeMaxAttempts {
		t.Fatalf("generator calls = %d, want %d", calls, inviteCodeMaxAttempts)
	}
}
