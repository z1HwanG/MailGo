package store

import (
	"context"
	cryptorand "crypto/rand"
	"encoding/hex"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestOutboundQueueMetricsPostgres(t *testing.T) {
	dsn := os.Getenv("MAILGO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set MAILGO_TEST_DATABASE_URL to a disposable PostgreSQL database to run this test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	var raw [6]byte
	if _, err := cryptorand.Read(raw[:]); err != nil {
		t.Fatal(err)
	}
	schema := "metrics_" + hex.EncodeToString(raw[:])
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Exec(ctx, `CREATE SCHEMA `+quoted); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = admin.Exec(context.Background(), `DROP SCHEMA `+quoted+` CASCADE`)
	}()

	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := pool.Exec(ctx, `CREATE TABLE outbound_queue (
		id BIGSERIAL PRIMARY KEY,
		done BOOLEAN NOT NULL DEFAULT false,
		outcome TEXT NOT NULL DEFAULT 'pending',
		created_at TIMESTAMPTZ NOT NULL DEFAULT now()
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO outbound_queue (done, outcome, created_at) VALUES
		(false, 'pending', now() - interval '40 minutes'),
		(false, 'retrying', now() - interval '5 minutes'),
		(true, 'failed', now() - interval '2 hours'),
		(true, 'failed', now() - interval '1 hour'),
		(true, 'partial', now() - interval '3 hours'),
		(true, 'delivered', now() - interval '3 hours')`); err != nil {
		t.Fatal(err)
	}
	db := &DB{Pool: pool}
	got, err := db.OutboundQueueMetrics(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.Pending != 2 || got.Failed != 2 || got.OldestWaitSeconds < 2395 || got.OldestWaitSeconds > 2420 {
		t.Fatalf("queue metrics = %+v, want pending=2 failed=2 oldest~2400s", got)
	}
}
