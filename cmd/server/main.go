package main

import (
	"context"
	"crypto/tls"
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

	mail := &maildir.Store{Root: cfg.MaildirRoot}
	var tlsCfg *tls.Config
	if cfg.TLSCertPath != "" && cfg.TLSKeyPath != "" {
		cert, cerr := tls.LoadX509KeyPair(cfg.TLSCertPath, cfg.TLSKeyPath)
		if cerr != nil {
			log.Fatalf("load TLS cert/key: %v", cerr)
		}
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

	backups := &backup.Service{Dir: cfg.BackupDir, Maildir: cfg.MaildirRoot, Export: db}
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
	webHandler := webapi.New(cfg, db, mail, backups, inject, signer).Handler()
	if bootEmail := os.Getenv("BOOTSTRAP_ADMIN_EMAIL"); bootEmail != "" {
		if bootPass := os.Getenv("BOOTSTRAP_ADMIN_PASSWORD"); bootPass != "" {
			if err := db.EnsureBootstrapAdmin(ctx, bootEmail, bootPass); err != nil {
				log.Printf("bootstrap admin: %v", err)
			} else {
				log.Printf("bootstrap admin ensured for %s", bootEmail)
			}
		}
	}
	httpSrv := &http.Server{Addr: cfg.HTTPAddr, Handler: webHandler, ReadHeaderTimeout: 10 * time.Second}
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
