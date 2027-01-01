package backup

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestCreateRefusesPlaintextArchiveWithoutKey(t *testing.T) {
	for _, trigger := range []string{"manual", "scheduled"} {
		svc := &Service{Dir: t.TempDir(), Maildir: t.TempDir(), Export: fakeExporter{}}
		if got := svc.EncryptionMode(); got != EncryptionModeBlocked {
			t.Fatalf("encryption mode = %s, want %s", got, EncryptionModeBlocked)
		}
		_, err := svc.create(context.Background(), trigger)
		if err == nil {
			t.Fatalf("%s create without an encryption key must be refused", trigger)
		}
		if !errors.Is(err, ErrBackupEncryptionKeyMissing) {
			t.Fatalf("%s refusal error = %v, want ErrBackupEncryptionKeyMissing", trigger, err)
		}
		for _, want := range []string{"BACKUP_ENCRYPTION_KEY", "BACKUP_ALLOW_PLAINTEXT", "offline"} {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("%s refusal message %q must mention %q", trigger, err.Error(), want)
			}
		}
		entries, readErr := os.ReadDir(svc.Dir)
		if readErr != nil {
			t.Fatal(readErr)
		}
		for _, entry := range entries {
			if entry.Name() != opsBackupStatusFilename {
				t.Fatalf("%s refused create left %s behind", trigger, entry.Name())
			}
		}
		status, statusErr := svc.OpsStatus(context.Background())
		if statusErr != nil {
			t.Fatal(statusErr)
		}
		if status.LastRunState != OpsRunFailed || status.LastRunTrigger != trigger {
			t.Fatalf("%s backup status = %+v, want a failed run", trigger, status)
		}
	}
}
