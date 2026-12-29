package main

import (
	"fmt"
	"io"
	"os"

	"github.com/z1HwanG/MailGo/internal/backup"
)

func runCLI(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: mailgo backup-extract-config <archive-path> <new-output-path>")
		return 2
	}
	switch args[0] {
	case "backup-extract-config":
		return runBackupExtractConfig(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown command %q\n", args[0])
		return 2
	}
}

func runBackupExtractConfig(args []string, stdout, stderr io.Writer) int {
	if len(args) != 2 || args[0] == "" || args[1] == "" {
		fmt.Fprintln(stderr, "usage: mailgo backup-extract-config <archive-path> <new-output-path>")
		return 2
	}
	// The key comes only from the existing environment configuration; never from argv.
	key := os.Getenv("BACKUP_ENCRYPTION_KEY")
	if err := backup.ExtractRuntimeConfigFile(args[0], args[1], key); err != nil {
		fmt.Fprintf(stderr, "backup-extract-config: %v\n", err)
		return 1
	}
	// Never print snapshot contents; only report the destination path.
	fmt.Fprintf(stdout, "runtime configuration snapshot written to %s\n", args[1])
	return 0
}
