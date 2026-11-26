// Command worker processes only PrimeClassy's dedicated notification queue.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/kmsitcomputer/primeclassy-go/internal/config"
	"github.com/kmsitcomputer/primeclassy-go/internal/db"
	"github.com/kmsitcomputer/primeclassy-go/internal/jobs"
	"github.com/kmsitcomputer/primeclassy-go/internal/notificationworker"
	"github.com/kmsitcomputer/primeclassy-go/internal/transactionimport"
)

func main() {
	once := flag.Bool("once", false, "process at most one queued notification job and exit")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cfg, err := config.Load(config.FileGetter(".env"))
	if err != nil {
		slog.Error("worker configuration failed", "error", err)
		os.Exit(1)
	}
	database, err := db.Open(ctx, cfg.DB)
	if err != nil {
		slog.Error("worker database connection failed", "error", err)
		os.Exit(1)
	}
	defer database.Close()
	lock, err := database.Conn(ctx)
	if err != nil {
		slog.Error("worker lock connection failed", "error", err)
		os.Exit(1)
	}
	defer lock.Close()
	var acquired int
	if err := lock.QueryRowContext(ctx, `SELECT GET_LOCK('primeclassy:notify:worker',0)`).Scan(&acquired); err != nil || acquired != 1 {
		slog.Error("notification worker is already running", "error", err)
		os.Exit(1)
	}
	defer func() {
		_, _ = lock.ExecContext(context.Background(), `SELECT RELEASE_LOCK('primeclassy:notify:worker')`)
	}()
	importLock, err := database.Conn(ctx)
	if err != nil {
		slog.Error("transaction import worker lock connection failed", "error", err)
		os.Exit(1)
	}
	defer importLock.Close()
	var importLockAcquired int
	if err := importLock.QueryRowContext(ctx, `SELECT GET_LOCK('primeclassy:transaction-import:worker',0)`).Scan(&importLockAcquired); err != nil || importLockAcquired != 1 {
		slog.Error("transaction import worker is already running", "error", err)
		os.Exit(1)
	}
	defer func() {
		_, _ = importLock.ExecContext(context.Background(), `SELECT RELEASE_LOCK('primeclassy:transaction-import:worker')`)
	}()

	handler := notificationworker.New(database, cfg.AppKey)
	importWorker := &transactionimport.ExecutionWorker{DB: database, Snapshots: transactionimport.SnapshotStore{PrivateRoot: cfg.StorageRoot}, Owner: fmt.Sprintf("worker-%d", os.Getpid()), CreateOrder: transactionimport.NewCanonicalOrderCreator(database, cfg)}
	slog.Info("worker started", "queue", jobs.NotificationQueue, "transaction_import", true)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		processed, err := jobs.Process(ctx, database, handler)
		if err != nil && !errors.Is(err, context.Canceled) {
			slog.Error("notification job failed", "error", err)
		}
		importProcessed, importErr := importWorker.ProcessNext(ctx)
		if importErr != nil && !errors.Is(importErr, context.Canceled) {
			slog.Error("transaction import execution failed", "error", importErr)
		}
		processed = processed || importProcessed
		if ctx.Err() != nil {
			break
		}
		if *once {
			break
		}
		if !processed {
			select {
			case <-ctx.Done():
			case <-ticker.C:
			}
		}
	}
	slog.Info("notification worker stopped")
}
