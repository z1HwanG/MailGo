package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/z1HwanG/MailGo/internal/backup"
	"github.com/z1HwanG/MailGo/internal/config"
	"github.com/z1HwanG/MailGo/internal/dkim"
	"github.com/z1HwanG/MailGo/internal/imapsrv"
	"github.com/z1HwanG/MailGo/internal/maildir"
	"github.com/z1HwanG/MailGo/internal/notify"
	"github.com/z1HwanG/MailGo/internal/outbound"
	"github.com/z1HwanG/MailGo/internal/smtpsrv"
	"github.com/z1HwanG/MailGo/internal/store"
	"github.com/z1HwanG/MailGo/internal/webapi"
)

func main() {
	if len(os.Args) > 1 {
		os.Exit(runCLI(os.Args[1:], os.Stdout, os.Stderr))
	}
	runServer()
}

func runServer() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var db *store.DB
	for i := 0; i < 30; i++ {
		db, err = store.Connect(ctx, cfg.DatabaseURL)
		if err == nil {
			break
		}
		log.Printf("waiting for postgres: %v", err)
		time.Sleep(2 * time.Second)
	}
	if err != nil {
		log.Fatalf("database unreachable: %v", err)
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		log.Fatalf("migrate: %v", err)
	}
	go func() {
		ticker := time.NewTicker(6 * time.Hour)
		defer ticker.Stop()
		for {
			pruneCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
			if err := db.PruneAuthSecurityData(pruneCtx); err != nil {
				log.Printf("prune auth security data: %v", err)
			}
			cancel()
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()

	mail := &maildir.Store{Root: cfg.MaildirRoot}
	var tlsCfg *tls.Config
	if cfg.TLSCertPath != "" && cfg.TLSKeyPath != "" {
		cert, cerr := tls.LoadX509KeyPair(cfg.TLSCertPath, cfg.TLSKeyPath)
		if cerr != nil {
			log.Fatalf("load TLS cert/key: %v", cerr)
		}
		leaf := cert.Leaf
		if leaf == nil && len(cert.Certificate) > 0 {
			leaf, cerr = x509.ParseCertificate(cert.Certificate[0])
		}
		if leaf == nil {
			log.Fatalf("load TLS cert/key: missing leaf certificate")
		}
		cfg.TLSCertNotAfter = leaf.NotAfter
		tlsCfg = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	}
	fallbackSigner, derr := dkim.LoadSigner(cfg.DKIMKeyPath, cfg.DKIMDomain, cfg.DKIMSelector)
	if derr != nil {
		log.Fatalf("load DKIM key: %v", derr)
	}
	signer := dkim.NewManager(fallbackSigner, func(domain string) (string, string, error) {
		qctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		return db.GetDomainDKIM(qctx, domain)
	})
	smtpsrv.New(cfg, db, mail, tlsCfg, signer).Start()
	imapsrv.New(cfg, db, mail, tlsCfg).Start()

	backups := &backup.Service{
		Dir:           cfg.BackupDir,
		Maildir:       cfg.MaildirRoot,
		Export:        db,
		EncryptionKey: cfg.BackupEncryptionKey,
		UploadCommand: cfg.BackupUploadCommand,
		UploadTimeout: cfg.BackupUploadTimeout,
	}
	backups.AllowPlaintext = cfg.BackupAllowPlaintext
	backupProvider := func(ctx context.Context) (backup.Schedule, error) {
		values, err := db.GetSettings(ctx)
		if err != nil {
			return backup.Schedule{}, err
		}
		return backup.ScheduleFromSettings(values, backup.Schedule{
			Interval: cfg.BackupInterval,
			Keep:     cfg.BackupKeep,
		}), nil
	}
	go backups.RunScheduler(ctx, backupProvider)
	spoolDir := cfg.DataDir + string(os.PathSeparator) + "spool"
	inject := &smtpsrv.Injector{Mail: mail, DB: db, SpoolDir: spoolDir, DKIM: signer, Notifier: notify.New(db)}
	worker := outbound.New(cfg, db)
	worker.EnableLocalDelivery(mail, notify.New(db))
	go worker.Run(ctx)
	inject.Notify = worker.Notify
	webApp := webapi.New(cfg, db, mail, backups, inject, signer)
	go webApp.StartOpsAlerts(ctx)
	webHandler := webApp.Handler()
	bootEmail := os.Getenv("BOOTSTRAP_ADMIN_EMAIL")
	bootPass := os.Getenv("BOOTSTRAP_ADMIN_PASSWORD")
	bootResult, err := db.EnsureBootstrapAdmin(ctx, bootEmail, bootPass)
	if err != nil {
		log.Printf("bootstrap admin: %v", err)
	} else if bootResult == store.BootstrapAdminCreated {
		log.Printf("bootstrap admin: created initial admin %s with INBOX", bootEmail)
	} else if bootEmail != "" || bootPass != "" {
		switch bootResult {
		case store.BootstrapAdminExistingUsers:
			log.Printf("bootstrap admin: skipped (database already has users)")
		case store.BootstrapAdminAlreadyInitialized:
			log.Printf("bootstrap admin: skipped (already initialized)")
		default:
			log.Printf("bootstrap admin: skipped (set both BOOTSTRAP_ADMIN_EMAIL and BOOTSTRAP_ADMIN_PASSWORD)")
		}
	}
	httpSrv := webapi.NewHTTPServer(cfg.HTTPAddr, webHandler)
	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutCtx)
	}()
	log.Printf("admin HTTP listening on %s", cfg.HTTPAddr)
	if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("http: %v", err)
	}
}
