package transactionimport

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/kmsitcomputer/primeclassy-go/internal/auth"
	"github.com/kmsitcomputer/primeclassy-go/internal/db"
	"github.com/kmsitcomputer/primeclassy-go/internal/orders"
	"github.com/xuri/excelize/v2"
)

func TestPersistenceBatchIsolationAndFencing(t *testing.T) {
	dsn := os.Getenv("IMPORT_ISOLATED_TEST_DSN")
	if dsn == "" {
		t.Skip("set IMPORT_ISOLATED_TEST_DSN for a dedicated synthetic schema")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil || !strings.HasSuffix(cfg.DBName, "_testing") {
		t.Fatal("test requires the dedicated transaction_import_testing schema")
	}
	cfg.ParseTime = true
	conn, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	d := &db.DB{DB: conn}
	batches := NewBatchRepository(d)
	items := Repository{DB: d}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var testingUser uint64
	if err := tx.QueryRowContext(ctx, "SELECT id FROM users ORDER BY id LIMIT 1").Scan(&testingUser); err != nil {
		t.Fatal(err)
	}
	var firstBatch, secondBatch Batch
	for _, target := range []*Batch{&firstBatch, &secondBatch} {
		snapshotID := make([]byte, 16)
		if _, err := rand.Read(snapshotID); err != nil {
			t.Fatal(err)
		}
		*target, err = batches.CreateBatch(ctx, tx, Batch{
			ScopeKind: "agent", ScopeID: 1, BusinessNamespaceID: "test-namespace", SourceMedia: "xlsx",
			RawDocumentFingerprint: make([]byte, 32), State: BatchStatePreviewed, CreatedByUserID: testingUser,
			SourceSnapshotID: snapshotID, SnapshotChecksum: make([]byte, 32), NamespaceConfigVersion: 1, SnapshotStorageKey: "test-snapshot",
		})
		if err != nil || target.ID == 0 {
			t.Fatalf("create batch: %+v, %v", target, err)
		}
	}
	key := Identity{Version: 1, ScopeKind: "agent", ScopeID: 1, NamespaceID: "test-namespace", ReferenceKind: "transaction", Reference: time.Now().UTC().Format(time.RFC3339Nano)}
	fp := sha256.Sum256([]byte("fixture"))
	claim, err := items.ClaimIdentity(ctx, tx, key, fp, fp)
	if err != nil || !claim.Created || claim.Conflict {
		t.Fatalf("claim: %+v, %v", claim, err)
	}
	locator := []byte(`{"worksheet":"Pesanan","row":2}`)
	occurrenceID, err := batches.RecordOccurrence(ctx, tx, SourceOccurrence{
		BatchID: firstBatch.ID, IdentityID: &claim.ItemID, ActorID: testingUser,
		EventKey: key.Digest(), Key: fp, Result: "ready", Locator: locator,
	})
	if err != nil || occurrenceID == 0 {
		t.Fatalf("record occurrence: %d, %v", occurrenceID, err)
	}
	replay, err := items.ClaimIdentity(ctx, tx, key, fp, fp)
	if err != nil || replay.Created || replay.Conflict || replay.ItemID != claim.ItemID {
		t.Fatalf("replay: %+v, %v", replay, err)
	}
	changed := sha256.Sum256([]byte("changed fixture"))
	conflict, err := items.ClaimIdentity(ctx, tx, key, fp, changed)
	if err != nil || conflict.Created || !conflict.Conflict || conflict.ItemID != claim.ItemID {
		t.Fatalf("conflict: %+v, %v", conflict, err)
	}
	if _, err := tx.ExecContext(ctx, "UPDATE transaction_import_items SET execution_state='ready' WHERE id=?", claim.ItemID); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	rows, err := batches.ListItemsByBatch(ctx, firstBatch.ID, 0, 10)
	if err != nil || len(rows) != 1 || rows[0].ID != claim.ItemID {
		t.Fatalf("batch items: %+v, %v", rows, err)
	}
	rows, err = batches.ListItemsByBatch(ctx, secondBatch.ID, 0, 10)
	if err != nil || len(rows) != 0 {
		t.Fatalf("unrelated batch items: %+v, %v", rows, err)
	}

	type attempt struct {
		lease Lease
		err   error
	}
	start, results := make(chan struct{}), make(chan attempt, 2)
	for _, owner := range []string{"worker-a", "worker-b"} {
		go func(owner string) {
			<-start
			lease, err := items.ClaimLease(ctx, claim.ItemID, owner, time.Minute)
			results <- attempt{lease, err}
		}(owner)
	}
	close(start)
	winner, loser := <-results, <-results
	if winner.err != nil {
		winner, loser = loser, winner
	}
	if winner.err != nil || !errors.Is(loser.err, ErrLeaseUnavailable) {
		t.Fatalf("competing leases: %+v, %+v", winner, loser)
	}
	lease := winner.lease
	if _, err := d.ExecContext(ctx, "UPDATE transaction_import_items SET lease_until=UTC_TIMESTAMP(6) WHERE id=?", claim.ItemID); err != nil {
		t.Fatal(err)
	}
	successor, err := items.ClaimLease(ctx, claim.ItemID, "worker-successor", time.Minute)
	if err != nil || successor.Fence <= lease.Fence {
		t.Fatalf("successor lease: %+v, %v", successor, err)
	}
	for _, entry := range []Lease{lease, successor} {
		err := d.Tx(ctx, func(ctx context.Context, tx *sql.Tx) error {
			return items.SaveCheckpoint(ctx, tx, entry, "order_create")
		})
		if entry == lease && !errors.Is(err, ErrLeaseUnavailable) || entry == successor && err != nil {
			t.Fatalf("checkpoint for %s: %v", strings.TrimSpace(entry.Owner), err)
		}
	}
}

func TestLeaseRenewalPreventsCompetingTakeoverAndFencesExpiredOwner(t *testing.T) {
	dsn := os.Getenv("IMPORT_ISOLATED_TEST_DSN")
	if dsn == "" {
		t.Skip("set IMPORT_ISOLATED_TEST_DSN for a dedicated synthetic schema")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil || !strings.HasSuffix(cfg.DBName, "_testing") {
		t.Fatal("test requires the dedicated transaction_import_testing schema")
	}
	cfg.ParseTime = true
	conn, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	d := &db.DB{DB: conn}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var actorID uint64
	if err := conn.QueryRowContext(ctx, "SELECT id FROM users WHERE status='active' ORDER BY id LIMIT 1").Scan(&actorID); err != nil {
		t.Fatal(err)
	}
	var raw string
	if err := conn.QueryRowContext(ctx, "SELECT value FROM settings WHERE `group`=? AND `key` LIKE ? AND JSON_UNQUOTE(JSON_EXTRACT(value,'$.status'))='active' ORDER BY `key` LIMIT 1", NamespaceGroup, NamespaceConfigKey+"%").Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var ns NamespaceConfig
	if err := json.Unmarshal([]byte(raw), &ns); err != nil {
		t.Fatal(err)
	}

	batchRepo := NewBatchRepository(d)
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	snapshotID, fingerprint, checksum := make([]byte, 16), sha256.Sum256([]byte(t.Name())), sha256.Sum256([]byte("lease-renewal"))
	batch, err := batchRepo.CreateBatch(ctx, tx, Batch{ScopeKind: "agent", ScopeID: ns.ScopeID, BusinessNamespaceID: ns.NamespaceID, SourceMedia: "xlsx", RawDocumentFingerprint: fingerprint[:], State: BatchStatePreviewed, CreatedByUserID: actorID, SourceSnapshotID: snapshotID, SnapshotChecksum: checksum[:], NamespaceConfigVersion: ns.ConfigVersion})
	if err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	identity := Identity{Version: 1, ScopeKind: "agent", ScopeID: ns.ScopeID, NamespaceID: ns.NamespaceID, ReferenceKind: "transaction", Reference: "LEASE-RENEW-" + time.Now().UTC().Format("20060102T150405.000000000")}
	semantic, canonical := sha256.Sum256([]byte("lease-renewal-semantic")), sha256.Sum256([]byte("lease-renewal-canonical"))
	claim, err := (Repository{DB: d}).ClaimIdentity(ctx, tx, identity, semantic, canonical)
	if err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	key := identity.Digest()
	if _, err := batchRepo.RecordOccurrence(ctx, tx, SourceOccurrence{BatchID: batch.ID, IdentityID: &claim.ItemID, ActorID: actorID, EventKey: key, Key: key, Result: "ready", Locator: json.RawMessage(`{"worksheet":"Pesanan","row":2}`)}); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, "UPDATE transaction_import_items SET execution_state='ready' WHERE id=?", claim.ItemID); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = conn.ExecContext(context.Background(), "DELETE FROM transaction_import_events WHERE batch_id=?", batch.ID)
		_, _ = conn.ExecContext(context.Background(), "DELETE FROM transaction_import_items WHERE id=?", claim.ItemID)
		_, _ = conn.ExecContext(context.Background(), "DELETE FROM transaction_import_batches WHERE id=?", batch.ID)
	}()

	repo := Repository{DB: d}
	owner, err := repo.ClaimLease(ctx, claim.ItemID, "renewal-owner", 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if err := repo.RenewLease(ctx, owner, 5*time.Second); err != nil {
		t.Fatalf("active owner failed to renew lease: %v", err)
	}
	if _, err := repo.ClaimLease(ctx, claim.ItemID, "competing-owner", time.Second); !errors.Is(err, ErrLeaseUnavailable) {
		t.Fatalf("competing owner took over renewed lease: %v", err)
	}
	if _, err := conn.ExecContext(ctx, "UPDATE transaction_import_items SET lease_until=UTC_TIMESTAMP(6) WHERE id=?", claim.ItemID); err != nil {
		t.Fatal(err)
	}
	successor, err := repo.ClaimLease(ctx, claim.ItemID, "successor-owner", time.Second)
	if err != nil || successor.Fence <= owner.Fence {
		t.Fatalf("expired lease takeover successor=%+v err=%v", successor, err)
	}
	if err := repo.RenewLease(ctx, owner, time.Second); !errors.Is(err, ErrLeaseUnavailable) {
		t.Fatalf("stale fence renewed lease: %v", err)
	}
}

func TestExecutionWorkerCompetingClaimsInvokeCanonicalCreatorOnce(t *testing.T) {
	dsn := os.Getenv("IMPORT_ISOLATED_TEST_DSN")
	if dsn == "" {
		t.Skip("set IMPORT_ISOLATED_TEST_DSN for a dedicated synthetic schema")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil || !strings.HasSuffix(cfg.DBName, "_testing") {
		t.Fatal("test requires the dedicated transaction_import_testing schema")
	}
	cfg.ParseTime = true
	conn, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	d := &db.DB{DB: conn}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	var actorID uint64
	if err := conn.QueryRowContext(ctx, "SELECT id FROM users WHERE status='active' ORDER BY id LIMIT 1").Scan(&actorID); err != nil {
		t.Fatal(err)
	}
	var namespaceRaw string
	if err := conn.QueryRowContext(ctx, "SELECT value FROM settings WHERE `group`=? AND `key` LIKE ? AND JSON_UNQUOTE(JSON_EXTRACT(value,'$.status'))='active' ORDER BY `key` LIMIT 1", NamespaceGroup, NamespaceConfigKey+"%").Scan(&namespaceRaw); err != nil {
		t.Fatal(err)
	}
	var namespace NamespaceConfig
	if err := json.Unmarshal([]byte(namespaceRaw), &namespace); err != nil || namespace.Status != "active" {
		t.Fatalf("synthetic active namespace unavailable: %+v, %v", namespace, err)
	}
	batchRepo := NewBatchRepository(d)
	identityRepo := Repository{DB: d}
	snapshotID := make([]byte, 16)
	if _, err := rand.Read(snapshotID); err != nil {
		t.Fatal(err)
	}
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	rawFingerprint := sha256.Sum256([]byte(t.Name()))
	snapshotChecksum := sha256.Sum256([]byte("worker-race-snapshot"))
	batch, err := batchRepo.CreateBatch(ctx, tx, Batch{
		ScopeKind: "agent", ScopeID: namespace.ScopeID, BusinessNamespaceID: namespace.NamespaceID,
		SourceMedia: "xlsx", RawDocumentFingerprint: rawFingerprint[:],
		State: BatchStatePreviewed, CreatedByUserID: actorID, SourceSnapshotID: snapshotID,
		SnapshotChecksum: snapshotChecksum[:], NamespaceConfigVersion: namespace.ConfigVersion,
	})
	if err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	reference := "WORKER-RACE-" + time.Now().UTC().Format("20060102T150405.000000000")
	identity := Identity{Version: 1, ScopeKind: "agent", ScopeID: namespace.ScopeID, NamespaceID: namespace.NamespaceID, ReferenceKind: "transaction", Reference: reference}
	semantic := sha256.Sum256([]byte("worker-race-semantic"))
	canonical := sha256.Sum256([]byte("worker-race-canonical"))
	claim, err := identityRepo.ClaimIdentity(ctx, tx, identity, semantic, canonical)
	if err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	key := identity.Digest()
	if _, err := batchRepo.RecordOccurrence(ctx, tx, SourceOccurrence{
		BatchID: batch.ID, IdentityID: &claim.ItemID, ActorID: actorID, EventKey: key, Key: key,
		Result: "ready", Locator: json.RawMessage(`{"worksheet":"Pesanan","row":2}`),
	}); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	store := SnapshotStore{PrivateRoot: t.TempDir()}
	if err := batchRepo.SetItemCanonicalFingerprint(ctx, claim.ItemID, semantic, canonical); err != nil {
		t.Fatal(err)
	}
	order := NormalizedOrder{Fields: map[string]FieldValue{"source_transaction_ref": {Normalized: reference}}, Details: []map[string]FieldValue{{"quantity": {Normalized: "1"}}}}
	if err := batchRepo.SaveConfirmedPayload(ctx, batch.ID, claim.ItemID, actorID, namespace.ConfigVersion, canonical, order, store); err != nil {
		t.Fatal(err)
	}
	if err := batchRepo.SetBatchState(ctx, batch.ID, BatchStateProcessing); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_, _ = conn.ExecContext(cleanupCtx, "DELETE FROM transaction_import_events WHERE batch_id=?", batch.ID)
		_, _ = conn.ExecContext(cleanupCtx, "DELETE FROM transaction_import_items WHERE id=?", claim.ItemID)
		_, _ = conn.ExecContext(cleanupCtx, "DELETE FROM transaction_import_batches WHERE id=?", batch.ID)
	}()

	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	var calls int32
	creator := func(context.Context, *auth.User, Batch, Item, ConfirmedPayload) (uint64, error) {
		atomic.AddInt32(&calls, 1)
		entered <- struct{}{}
		<-release
		return 0, nil // no canonical effect: worker must require reconciliation
	}
	workers := []*ExecutionWorker{
		{DB: d, Snapshots: store, Owner: "race-worker-a", Lease: 200 * time.Millisecond, CreateOrder: creator},
		{DB: d, Snapshots: store, Owner: "race-worker-b", Lease: 200 * time.Millisecond, CreateOrder: creator},
	}
	type result struct {
		processed bool
		err       error
	}
	results := make(chan result, 2)
	go func() { processed, err := workers[0].ProcessBatch(ctx, batch.ID); results <- result{processed, err} }()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("first worker never acquired the execution lease")
	}
	// Hold the canonical creator beyond the initial lease. Its heartbeat must
	// keep the second worker from taking over while the first is still active.
	time.Sleep(350 * time.Millisecond)
	go func() { processed, err := workers[1].ProcessBatch(ctx, batch.ID); results <- result{processed, err} }()
	select {
	case <-entered:
		close(release)
		t.Fatal("competing worker entered canonical creator while first lease was renewed")
	case <-time.After(100 * time.Millisecond):
	}
	second := <-results
	if second.err != nil {
		close(release)
		t.Fatalf("competing worker returned error: %v", second.err)
	}
	close(release)
	first := <-results
	if first.err != nil || atomic.LoadInt32(&calls) != 1 {
		t.Fatalf("winner processed=%v err=%v calls=%d", first.processed, first.err, atomic.LoadInt32(&calls))
	}
	item, err := batchRepo.GetItem(ctx, claim.ItemID)
	if err != nil || item.ExecutionState != ItemStateReconciliationRequired || item.CanonicalOrderID != nil {
		t.Fatalf("fenced worker result item=%+v err=%v", item, err)
	}
}

func TestExecutionWorkerFaultClassificationMatrix(t *testing.T) {
	dsn := os.Getenv("IMPORT_ISOLATED_TEST_DSN")
	if dsn == "" {
		t.Skip("set IMPORT_ISOLATED_TEST_DSN for a dedicated synthetic schema")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil || !strings.HasSuffix(cfg.DBName, "_testing") {
		t.Fatal("test requires a dedicated *_testing schema")
	}
	cfg.ParseTime = true
	conn, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	d := &db.DB{DB: conn}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var actorID uint64
	if err := conn.QueryRowContext(ctx, `SELECT u.id FROM users u JOIN roles r ON r.id=u.role_id WHERE r.slug='super_admin' AND u.status='active' ORDER BY u.id LIMIT 1`).Scan(&actorID); err != nil {
		t.Fatal(err)
	}
	var namespaceRaw string
	if err := conn.QueryRowContext(ctx, `SELECT value FROM settings WHERE `+"`group`"+`=? AND `+"`key`"+` LIKE ? AND JSON_UNQUOTE(JSON_EXTRACT(value,'$.status'))='active' AND JSON_UNQUOTE(JSON_EXTRACT(value,'$.scope_kind'))='agent' ORDER BY `+"`key`"+` LIMIT 1`, NamespaceGroup, NamespaceConfigKey+"%").Scan(&namespaceRaw); err != nil {
		t.Fatal(err)
	}
	var namespace NamespaceConfig
	if err := json.Unmarshal([]byte(namespaceRaw), &namespace); err != nil || namespace.Status != "active" || namespace.ScopeKind != "agent" {
		t.Fatalf("active synthetic Agent namespace unavailable: %+v err=%v", namespace, err)
	}
	batches, identities := NewBatchRepository(d), Repository{DB: d}
	snapshotID := make([]byte, 16)
	if _, err := rand.Read(snapshotID); err != nil {
		t.Fatal(err)
	}
	fingerprint := sha256.Sum256([]byte(t.Name() + time.Now().UTC().Format(time.RFC3339Nano)))
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	batch, err := batches.CreateBatch(ctx, tx, Batch{
		ScopeKind: "agent", ScopeID: namespace.ScopeID, BusinessNamespaceID: namespace.NamespaceID,
		SourceMedia: "xlsx", RawDocumentFingerprint: fingerprint[:], State: BatchStatePreviewed,
		CreatedByUserID: actorID, SourceSnapshotID: snapshotID, SnapshotChecksum: fingerprint[:],
		NamespaceConfigVersion: namespace.ConfigVersion,
	})
	if err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	store := SnapshotStore{PrivateRoot: t.TempDir()}
	referencePrefix := "FAULT-MATRIX-" + fmt.Sprintf("%x", fingerprint[:6])
	refs := []string{referencePrefix + "-transient", referencePrefix + "-permanent", referencePrefix + "-missing-id", referencePrefix + "-tampered-snapshot", referencePrefix + "-malformed-snapshot", referencePrefix + "-missing-snapshot"}
	canonical := sha256.Sum256([]byte("canonical-" + referencePrefix))
	itemIDs := make([]uint64, 0, len(refs))
	semantics := make([][32]byte, 0, len(refs))
	for _, reference := range refs {
		semantic := sha256.Sum256([]byte("semantic-" + reference))
		identity := Identity{Version: 1, ScopeKind: "agent", ScopeID: namespace.ScopeID, NamespaceID: namespace.NamespaceID, ReferenceKind: "transaction", Reference: reference}
		claim, claimErr := identities.ClaimIdentity(ctx, tx, identity, semantic, canonical)
		if claimErr != nil {
			_ = tx.Rollback()
			t.Fatalf("claim %s: %v", reference, claimErr)
		}
		key := identity.Digest()
		occurrenceID, occurrenceErr := batches.RecordOccurrence(ctx, tx, SourceOccurrence{BatchID: batch.ID, IdentityID: &claim.ItemID, ActorID: actorID, EventKey: key, Key: key, Result: "ready", Locator: json.RawMessage(`{"worksheet":"Pesanan","row":2}`)})
		if occurrenceErr != nil || occurrenceID == 0 {
			_ = tx.Rollback()
			t.Fatalf("record %s occurrence=%d err=%v", reference, occurrenceID, occurrenceErr)
		}
		itemIDs = append(itemIDs, claim.ItemID)
		semantics = append(semantics, semantic)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	for i, reference := range refs {
		if err := batches.SetItemCanonicalFingerprint(ctx, itemIDs[i], semantics[i], canonical); err != nil {
			t.Fatal(err)
		}
		order := NormalizedOrder{Fields: map[string]FieldValue{"source_transaction_ref": {Normalized: reference}}, Details: []map[string]FieldValue{{"quantity": {Normalized: "1"}}}}
		if err := batches.SaveConfirmedPayload(ctx, batch.ID, itemIDs[i], actorID, namespace.ConfigVersion, canonical, order, store); err != nil {
			t.Fatal(err)
		}
	}
	// Malformed JSON with a matching persisted checksum and an absent snapshot
	// exercise the parse and storage failure paths separately from checksum tamper.
	malformed := []byte("{")
	malformedChecksum := sha256.Sum256(malformed)
	malformedKeyBytes := make([]byte, 16)
	if _, err := rand.Read(malformedKeyBytes); err != nil {
		t.Fatal(err)
	}
	malformedKey := hex.EncodeToString(malformedKeyBytes)
	if _, err := store.PutAtKey(malformedKey, malformed); err != nil {
		t.Fatal(err)
	}
	if err := batches.RecordExecutionPayload(ctx, batch.ID, itemIDs[4], actorID, ExecutionPayloadRef{StorageKey: malformedKey, Checksum: hex.EncodeToString(malformedChecksum[:])}); err != nil {
		t.Fatal(err)
	}
	absentChecksum := sha256.Sum256([]byte("snapshot intentionally absent"))
	absentKeyBytes := make([]byte, 16)
	if _, err := rand.Read(absentKeyBytes); err != nil {
		t.Fatal(err)
	}
	absentKey := hex.EncodeToString(absentKeyBytes)
	if err := batches.RecordExecutionPayload(ctx, batch.ID, itemIDs[5], actorID, ExecutionPayloadRef{StorageKey: absentKey, Checksum: hex.EncodeToString(absentChecksum[:])}); err != nil {
		t.Fatal(err)
	}
	// Snapshots whose checksum is invalid, whose JSON is malformed, or which are
	// missing entirely must be quarantined before the canonical creator runs.
	payloadRefs, err := batches.ListExecutionPayloads(ctx, batch.ID)
	if err != nil {
		t.Fatal(err)
	}
	tamperedRef, ok := payloadRefs[itemIDs[3]]
	if !ok {
		t.Fatal("tampered snapshot payload reference missing")
	}
	if err := os.WriteFile(filepath.Join(store.PrivateRoot, "transaction-import-snapshots", tamperedRef.StorageKey), []byte("tampered after confirmation"), 0600); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_, _ = conn.ExecContext(cleanupCtx, "DELETE FROM transaction_import_events WHERE batch_id=?", batch.ID)
		for _, itemID := range itemIDs {
			_, _ = conn.ExecContext(cleanupCtx, "DELETE FROM transaction_import_items WHERE id=?", itemID)
		}
		_, _ = conn.ExecContext(cleanupCtx, "DELETE FROM transaction_import_batches WHERE id=?", batch.ID)
	}()
	if err := batches.SetBatchState(ctx, batch.ID, BatchStateProcessing); err != nil {
		t.Fatal(err)
	}
	before, err := batches.ListItemsByBatch(ctx, batch.ID, 0, 1000)
	if err != nil || len(before) != len(itemIDs) {
		t.Fatalf("fault matrix input rows=%d want=%d err=%v", len(before), len(itemIDs), err)
	}
	creator := func(_ context.Context, _ *auth.User, _ Batch, item Item, _ ConfirmedPayload) (uint64, error) {
		switch item.NormalizedReference {
		case refs[0]:
			return 0, errors.New("synthetic transient storage failure")
		case refs[1]:
			return 0, ErrValidationFailed
		case refs[3], refs[4], refs[5]:
			t.Errorf("worker invoked canonical creator for invalid confirmed snapshot: %s", item.NormalizedReference)
			return 0, nil
		default:
			return 0, nil
		}
	}
	worker := ExecutionWorker{DB: d, Snapshots: store, Owner: "fault-matrix-worker", Lease: time.Second, CreateOrder: creator}
	// Quarantined items stop a pass so an operator can inspect the fault. Repeated
	// batch recovery passes must isolate each corrupt snapshot and still reach
	// later rows instead of leaving them stranded behind the first fault.
	for pass := 0; pass < len(refs); pass++ {
		if _, err := worker.ProcessBatch(ctx, batch.ID); err != nil {
			t.Fatalf("fault recovery pass %d: %v", pass+1, err)
		}
	}
	want := []ItemState{ItemStateRetryableFailure, ItemStateTerminalFailure, ItemStateReconciliationRequired, ItemStateReconciliationRequired, ItemStateReconciliationRequired, ItemStateReconciliationRequired}
	for i, itemID := range itemIDs {
		item, err := batches.GetItem(ctx, itemID)
		if err != nil || item.ExecutionState != want[i] {
			t.Errorf("fault class %q state=%q err=%v; want %q", refs[i], item.ExecutionState, err, want[i])
		}
	}
}

func TestExecutionWorkerStopsWhenConfirmedActorIsRevoked(t *testing.T) {
	dsn := os.Getenv("IMPORT_ISOLATED_TEST_DSN")
	if dsn == "" {
		t.Skip("set IMPORT_ISOLATED_TEST_DSN for a dedicated synthetic schema")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil || !strings.HasSuffix(cfg.DBName, "_testing") {
		t.Fatal("test requires the dedicated transaction_import_testing schema")
	}
	cfg.ParseTime = true
	conn, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	d := &db.DB{DB: conn}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	var actorID int64
	var priorStatus string
	if err := conn.QueryRowContext(ctx, `SELECT u.id,u.status FROM users u JOIN roles r ON r.id=u.role_id WHERE r.slug='super_admin' AND u.status='active' ORDER BY u.id LIMIT 1`).Scan(&actorID, &priorStatus); err != nil {
		t.Fatal(err)
	}
	var branchID uint64
	queryBranch := "SELECT CAST(JSON_UNQUOTE(JSON_EXTRACT(value,'$.scope_id')) AS UNSIGNED) FROM settings WHERE `group`=? AND JSON_UNQUOTE(JSON_EXTRACT(value,'$.scope_kind'))='agent' AND JSON_UNQUOTE(JSON_EXTRACT(value,'$.status'))='active' ORDER BY `key` LIMIT 1"
	if err := conn.QueryRowContext(ctx, queryBranch, NamespaceGroup).Scan(&branchID); err != nil || branchID == 0 {
		t.Fatalf("synthetic active Agent namespace unavailable: branch=%d err=%v", branchID, err)
	}
	defer func() {
		_, _ = conn.ExecContext(context.Background(), "UPDATE users SET status=? WHERE id=?", priorStatus, actorID)
	}()
	actor := &auth.User{ID: actorID, Status: "active", Role: "super_admin"}
	namespaces := NamespaceService{DB: d, Actor: actor}
	suffix := sha256.Sum256([]byte(t.Name() + time.Now().UTC().Format(time.RFC3339Nano)))
	namespaceID := fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", suffix[:4], suffix[4:6], suffix[6:8], suffix[8:10], suffix[10:16])
	namespace, err := namespaces.Create(ctx, NamespaceCreateInput{
		NamespaceID: namespaceID, DisplayName: "Synthetic revoked actor", BusinessSourceIdentity: fmt.Sprintf("revoked-%x", suffix),
		ScopeKind: "agent", ScopeID: uint64(branchID), OwnerUserID: uint64(branchID), AuthorizedUserIDs: []uint64{uint64(actorID)},
		ReferencePolicy: ReferencePolicy{TransactionRefUnique: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	batchRepo := NewBatchRepository(d)
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	snapshotID := make([]byte, 16)
	if _, err := rand.Read(snapshotID); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	fingerprint := sha256.Sum256([]byte(t.Name()))
	checksum := sha256.Sum256([]byte("revoked-worker-payload"))
	batch, err := batchRepo.CreateBatch(ctx, tx, Batch{ScopeKind: "agent", ScopeID: uint64(branchID), BusinessNamespaceID: namespaceID, SourceMedia: "xlsx", RawDocumentFingerprint: fingerprint[:], State: BatchStatePreviewed, CreatedByUserID: uint64(actorID), SourceSnapshotID: snapshotID, SnapshotChecksum: checksum[:], NamespaceConfigVersion: namespace.ConfigVersion})
	if err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	reference := "REVOKED-WORKER-" + fmt.Sprintf("%x", suffix[:8])
	identity := Identity{Version: 1, ScopeKind: "agent", ScopeID: uint64(branchID), NamespaceID: namespaceID, ReferenceKind: "transaction_ref", Reference: reference}
	semantic, canonical := sha256.Sum256([]byte("revoked-worker-semantic")), sha256.Sum256([]byte("revoked-worker-canonical"))
	claim, err := (Repository{DB: d}).ClaimIdentity(ctx, tx, identity, semantic, canonical)
	if err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	key := identity.Digest()
	if _, err := batchRepo.RecordOccurrence(ctx, tx, SourceOccurrence{BatchID: batch.ID, IdentityID: &claim.ItemID, ActorID: uint64(actorID), EventKey: key, Key: key, Result: "ready", Locator: json.RawMessage(`{"worksheet":"Pesanan","row":2}`)}); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, "UPDATE transaction_import_items SET execution_state='ready' WHERE id=?", claim.ItemID); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = conn.ExecContext(context.Background(), "DELETE FROM transaction_import_events WHERE batch_id=?", batch.ID)
		_, _ = conn.ExecContext(context.Background(), "DELETE FROM transaction_import_items WHERE id=?", claim.ItemID)
		_, _ = conn.ExecContext(context.Background(), "DELETE FROM transaction_import_batches WHERE id=?", batch.ID)
		_, _ = conn.ExecContext(context.Background(), "DELETE FROM settings WHERE `key`=? AND `group`=?", namespaceSettingKey(namespaceID), NamespaceGroup)
	}()
	store := SnapshotStore{PrivateRoot: t.TempDir()}
	order := NormalizedOrder{Fields: map[string]FieldValue{"source_transaction_ref": {Normalized: reference}}, Details: []map[string]FieldValue{{"quantity": {Normalized: "1"}}}}
	if err := batchRepo.SaveConfirmedPayload(ctx, batch.ID, claim.ItemID, uint64(actorID), namespace.ConfigVersion, canonical, order, store); err != nil {
		t.Fatal(err)
	}
	if err := batchRepo.SetBatchState(ctx, batch.ID, BatchStateProcessing); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx, "UPDATE users SET status='inactive' WHERE id=?", actorID); err != nil {
		t.Fatal(err)
	}
	var creates atomic.Int32
	worker := ExecutionWorker{DB: d, Snapshots: store, Owner: "revoked-actor-worker", Lease: time.Second, CreateOrder: func(context.Context, *auth.User, Batch, Item, ConfirmedPayload) (uint64, error) {
		creates.Add(1)
		return 999, nil
	}}
	if _, err := worker.ProcessBatch(ctx, batch.ID); err != nil {
		t.Fatal(err)
	}
	item, err := batchRepo.GetItem(ctx, claim.ItemID)
	if err != nil || item.ExecutionState != ItemStateTerminalFailure || item.CanonicalOrderID != nil || creates.Load() != 0 {
		t.Fatalf("revoked actor reached canonical create: item=%+v creates=%d err=%v", item, creates.Load(), err)
	}
}

func TestCanonicalImportWriteRechecksRevokedActor(t *testing.T) {
	dsn := os.Getenv("IMPORT_ISOLATED_TEST_DSN")
	if dsn == "" {
		t.Skip("set IMPORT_ISOLATED_TEST_DSN for a dedicated synthetic schema")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil || !strings.HasSuffix(cfg.DBName, "_testing") {
		t.Fatal("test requires the dedicated transaction_import_testing schema")
	}
	cfg.ParseTime = true
	conn, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var actorID, branchID int64
	if err := conn.QueryRowContext(ctx, `SELECT u.id,u.agent_id FROM users u JOIN roles r ON r.id=u.role_id WHERE r.slug='agen' AND u.status='active' AND u.agent_id IS NOT NULL ORDER BY u.id LIMIT 1`).Scan(&actorID, &branchID); err != nil {
		t.Fatal(err)
	}
	var priorStatus string
	if err := conn.QueryRowContext(ctx, "SELECT status FROM users WHERE id=?", actorID).Scan(&priorStatus); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = conn.ExecContext(context.Background(), "UPDATE users SET status=? WHERE id=?", priorStatus, actorID)
	}()
	if _, err := conn.ExecContext(ctx, "UPDATE users SET status='inactive' WHERE id=?", actorID); err != nil {
		t.Fatal(err)
	}
	key := "import-revocation-check-" + time.Now().UTC().Format("20060102T150405.000000000")
	service := &orders.Service{Database: &db.DB{DB: conn}}
	_, _, err = service.CreateImported(ctx, orders.Input{ActorID: actorID, IdempotencyKey: key}, "agen", &branchID, branchID, 900010, 0)
	if !errors.Is(err, orders.ErrOrderNotFound) {
		t.Fatalf("revoked actor write err=%v; want canonical authorization rejection", err)
	}
	var created int
	if err := conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM orders WHERE idempotency_key=?", key).Scan(&created); err != nil || created != 0 {
		t.Fatalf("revoked actor created order count=%d err=%v", created, err)
	}
}

func TestIdentityClaimSecondaryInvoiceConflict(t *testing.T) {
	dsn := os.Getenv("IMPORT_ISOLATED_TEST_DSN")
	if dsn == "" {
		t.Skip("set IMPORT_ISOLATED_TEST_DSN for dedicated schema")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil || !strings.HasSuffix(cfg.DBName, "_testing") {
		t.Fatal("test requires dedicated schema")
	}
	conn, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	d := &db.DB{DB: conn}
	ctx := context.Background()
	repo := Repository{DB: d}
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	base := sha256.Sum256([]byte("source"))
	canonical := sha256.Sum256([]byte("canonical"))
	key := Identity{Version: 1, ScopeKind: "agent", ScopeID: 1, NamespaceID: "invoice-fallback-testing", ReferenceKind: "transaction_ref", Reference: "TX-ONLY", SecondaryReference: "INV-ONLY"}
	first, err := repo.ClaimIdentity(ctx, tx, key, base, canonical)
	if err != nil || !first.Created {
		t.Fatalf("first claim=%+v err=%v", first, err)
	}
	var persistedSecondary sql.NullString
	if err := tx.QueryRowContext(ctx, "SELECT CAST(secondary_reference AS CHAR) FROM transaction_import_items WHERE id=?", first.ItemID).Scan(&persistedSecondary); err != nil || !persistedSecondary.Valid || persistedSecondary.String != "INV-ONLY" {
		t.Fatalf("persisted secondary reference=%+v err=%v", persistedSecondary, err)
	}
	var storedReference string
	if err := tx.QueryRowContext(ctx, "SELECT CAST(normalized_reference AS CHAR) FROM transaction_import_items WHERE id=?", first.ItemID).Scan(&storedReference); err != nil || storedReference != "TX-ONLY" {
		t.Fatalf("stored identity ref=%q err=%v", storedReference, err)
	}
	replay, err := repo.ClaimIdentity(ctx, tx, key, base, canonical)
	if err != nil || replay.Created || replay.Conflict {
		t.Fatalf("exact replay=%+v err=%v", replay, err)
	}
	changed := key
	changed.SecondaryReference = "INV-CHANGED"
	if _, err := repo.ClaimIdentity(ctx, tx, changed, base, canonical); !errors.Is(err, ErrInvalidReference) {
		t.Fatalf("invoice change was not blocked: %v", err)
	}
	if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
		t.Fatal(err)
	}
}

// TestSQLCanonicalCatalogResolution exercises the resolver against the isolated
// canonical catalog schema rather than a mocked SQL driver. It inserts and
// removes one synthetic SKU row in the dedicated test schema.
func TestSQLCanonicalCatalogResolution(t *testing.T) {
	dsn := os.Getenv("IMPORT_ISOLATED_TEST_DSN")
	if dsn == "" {
		t.Skip("set IMPORT_ISOLATED_TEST_DSN for dedicated schema")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil || !strings.HasSuffix(cfg.DBName, "_testing") {
		t.Fatal("test requires dedicated transaction_import_testing schema")
	}
	conn, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	resolver := SQLCanonicalResolver{DB: &db.DB{DB: conn}}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	fixtureSKU := ensureImportCatalogFixtureSKU(t, conn)

	rows, err := conn.QueryContext(ctx, `SELECT cs.sku, cs.owner_type, cs.owner_id FROM catalog_skus cs
		WHERE ((cs.owner_type='product' AND EXISTS (
			SELECT 1 FROM products p WHERE p.id=cs.owner_id AND p.deleted_at IS NULL AND p.has_variations=0
		)) OR (cs.owner_type='variant' AND EXISTS (
			SELECT 1 FROM product_variations v JOIN products p ON p.id=v.product_id
			WHERE v.id=cs.owner_id AND p.deleted_at IS NULL AND p.has_variations=1
		))) AND cs.sku=? ORDER BY cs.sku`, fixtureSKU)
	if err != nil {
		t.Fatal(err)
	}
	type fixture struct {
		sku       string
		ownerType string
		ownerID   int64
	}
	var fixtures []fixture
	for rows.Next() {
		var f fixture
		if err := rows.Scan(&f.sku, &f.ownerType, &f.ownerID); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		fixtures = append(fixtures, f)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		t.Fatal(err)
	}
	rows.Close()
	if len(fixtures) == 0 {
		t.Fatal("isolated canonical schema has no catalog_skus fixture")
	}

	for _, f := range fixtures {
		line, err := resolver.ResolveCatalogLine(ctx, "agent", 1, f.sku)
		if err != nil {
			t.Fatalf("resolve fixture SKU %q (%s:%d): %v", f.sku, f.ownerType, f.ownerID, err)
		}
		switch f.ownerType {
		case "product":
			if line.ProductID != f.ownerID || line.VariationID != nil {
				t.Errorf("product SKU %q resolved to %+v", f.sku, line)
			}
		case "variant":
			if line.VariationID == nil || *line.VariationID != f.ownerID || line.ProductID <= 0 {
				t.Errorf("variant SKU %q resolved to %+v", f.sku, line)
			}
		default:
			t.Errorf("unexpected live catalog owner type %q for %q", f.ownerType, f.sku)
		}
	}

	missingSKU := "__transaction_import_missing_" + fmt.Sprintf("%x", sha256.Sum256([]byte(time.Now().UTC().Format(time.RFC3339Nano))))
	if _, err := resolver.ResolveCatalogLine(ctx, "agent", 1, missingSKU); !errors.Is(err, ErrEntityNotFound) {
		t.Fatalf("missing SKU error=%v, want ErrEntityNotFound", err)
	}
	if _, err := resolver.ResolveCatalogLine(ctx, "other", 1, fixtures[0].sku); !errors.Is(err, ErrCanonicalValidationUnavailable) {
		t.Fatalf("invalid scope error=%v, want unavailable", err)
	}
}

func ensureImportCatalogFixtureSKU(t *testing.T, conn *sql.DB) string {
	t.Helper()
	ctx := context.Background()
	var sku string
	err := conn.QueryRowContext(ctx, "SELECT sku FROM catalog_skus WHERE owner_type='product' AND owner_id=1").Scan(&sku)
	if err == nil {
		return sku
	}
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("read canonical product SKU fixture: %v", err)
	}
	if err := conn.QueryRowContext(ctx, "SELECT sku FROM products WHERE id=1 AND has_variations=0 AND deleted_at IS NULL").Scan(&sku); err != nil {
		t.Fatalf("read synthetic product fixture: %v", err)
	}
	if _, err := conn.ExecContext(ctx, `INSERT INTO catalog_skus(sku,owner_type,owner_id) VALUES(?,'product',1)`, sku); err != nil {
		t.Fatalf("seed synthetic canonical SKU: %v", err)
	}
	t.Cleanup(func() {
		_, _ = conn.ExecContext(context.Background(), "DELETE FROM catalog_skus WHERE sku=? AND owner_type='product' AND owner_id=1", sku)
	})
	return sku
}

func TestSQLCanonicalOrderResolutionUsesApprovedDisplayAliases(t *testing.T) {
	dsn := os.Getenv("IMPORT_ISOLATED_TEST_DSN")
	if dsn == "" {
		t.Skip("set IMPORT_ISOLATED_TEST_DSN for dedicated schema")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil || !strings.HasSuffix(cfg.DBName, "_testing") {
		t.Fatal("test requires dedicated transaction_import_testing schema")
	}
	conn, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ctx := context.Background()
	resolverSKU := ensureImportCatalogFixtureSKU(t, conn)
	for _, statement := range []string{
		`INSERT INTO users (id,role_id,agent_id,name,email,status,password,created_at,updated_at) VALUES (900010,11,10,'Synthetic buyer','synthetic-buyer-import@example.test','active','fixture',NOW(),NOW()) ON DUPLICATE KEY UPDATE status='active',agent_id=10`,
		`INSERT INTO payment_methods (id,code,name,type,is_active,created_at,updated_at) VALUES (900010,'cod','Synthetic COD','cod',1,NOW(),NOW()) ON DUPLICATE KEY UPDATE name=VALUES(name),is_active=1`,
	} {
		if _, err := conn.ExecContext(ctx, statement); err != nil {
			t.Fatalf("seed synthetic resolver fixture: %v", err)
		}
	}
	resolver := SQLCanonicalResolver{DB: &db.DB{DB: conn}}
	result, err := resolver.ResolveOrder(ctx, ImportItem{
		ScopeKind: "agent", ScopeID: 10, BuyerType: "consumer", BuyerReference: "900010",
		PaymentMethod: "COD", Details: []ImportDetail{{SKU: resolverSKU, Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("resolve canonical order: %v", err)
	}
	if len(result.Issues) != 0 || result.Buyer.ID != 900010 || result.ResolvedPaymentMethodCode != "cod" || len(result.Lines) != 1 || result.Lines[0].ProductID != 1 {
		t.Fatalf("unexpected canonical resolution: %+v", result)
	}
}

func TestNamespaceConfigurationTransaction(t *testing.T) {
	dsn := os.Getenv("IMPORT_ISOLATED_TEST_DSN")
	if dsn == "" {
		t.Skip("set IMPORT_ISOLATED_TEST_DSN for a dedicated synthetic schema")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil || !strings.HasSuffix(cfg.DBName, "_testing") {
		t.Fatal("test requires the dedicated transaction_import_testing schema")
	}
	conn, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	d := &db.DB{DB: conn}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	suffix := sha256.Sum256([]byte(time.Now().UTC().Format(time.RFC3339Nano)))
	input := NamespaceCreateInput{
		NamespaceID: fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", suffix[:4], suffix[4:6], suffix[6:8], suffix[8:10], suffix[10:16]),
		DisplayName: "Synthetic Import", BusinessSourceIdentity: fmt.Sprintf("%x", suffix),
		ScopeKind: "agent", ScopeID: 10, OwnerUserID: 10, AuthorizedUserIDs: []uint64{1},
		ReferencePolicy: ReferencePolicy{TransactionRefUnique: true},
	}
	agentID := int64(10)
	svc := NamespaceService{DB: d, Actor: &auth.User{ID: 1, AgentID: &agentID, Status: "active", Role: "super_admin"}}
	ns, err := svc.Create(ctx, input)
	if err != nil || ns.ConfigVersion != 1 {
		t.Fatalf("create namespace: %+v, %v", ns, err)
	}
	duplicate := input
	duplicate.NamespaceID = "00000000-0000-0000-0000-000000000001"
	if _, err := svc.Create(ctx, duplicate); !errors.Is(err, ErrNamespaceDuplicate) {
		t.Fatalf("duplicate logical source: %v", err)
	}
	duplicate = input
	duplicate.BusinessSourceIdentity += "-different"
	if _, err := svc.Create(ctx, duplicate); !errors.Is(err, ErrNamespaceDuplicate) {
		t.Fatalf("duplicate UUID: %v", err)
	}
	changed, err := svc.Update(ctx, input.NamespaceID, NamespaceUpdateInput{ExpectedVersion: 1, Status: "disabled"})
	if err != nil || changed.ConfigVersion != 2 {
		t.Fatalf("disable namespace: %+v, %v", changed, err)
	}
	if _, err := svc.Update(ctx, input.NamespaceID, NamespaceUpdateInput{ExpectedVersion: 1, Status: "retired"}); !errors.Is(err, ErrNamespaceConcurrency) {
		t.Fatalf("stale update: %v", err)
	}
	var auditCount int
	err = d.QueryRowContext(ctx, "SELECT COUNT(*) FROM activity_logs WHERE JSON_UNQUOTE(JSON_EXTRACT(properties,'$.namespace_id'))=?", input.NamespaceID).Scan(&auditCount)
	if err != nil || auditCount != 2 {
		t.Fatalf("audit events: %d, %v", auditCount, err)
	}
	svc.Actor.Role = "admin"
	if _, err := svc.Update(ctx, input.NamespaceID, NamespaceUpdateInput{ExpectedVersion: 2, Status: "retired"}); !errors.Is(err, ErrNamespaceForbidden) {
		t.Fatalf("unexpected namespace update access: %v", err)
	}
}

func TestNamespaceAccountOwnerAndReferencePolicyImmutable(t *testing.T) {
	dsn := os.Getenv("IMPORT_ISOLATED_TEST_DSN")
	if dsn == "" {
		t.Skip("set IMPORT_ISOLATED_TEST_DSN for a dedicated synthetic schema")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil || !strings.HasSuffix(cfg.DBName, "_testing") {
		t.Fatal("test requires dedicated schema")
	}
	conn, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	d := &db.DB{DB: conn}
	ctx := context.Background()
	sum := sha256.Sum256([]byte(time.Now().UTC().Format(time.RFC3339Nano)))
	input := NamespaceCreateInput{NamespaceID: fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", sum[:4], sum[4:6], sum[6:8], sum[8:10], sum[10:16]), DisplayName: "Account Namespace", BusinessSourceIdentity: fmt.Sprintf("account-%x", sum), ScopeKind: "account", ScopeID: 1, OwnerUserID: 1, AuthorizedUserIDs: []uint64{1}, ReferencePolicy: ReferencePolicy{TransactionRefUnique: true}}
	svc := NamespaceService{DB: d, Actor: &auth.User{ID: 1, Status: "active", Role: "super_admin"}}
	if _, err := svc.Create(ctx, input); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Update(ctx, input.NamespaceID, NamespaceUpdateInput{ExpectedVersion: 1, ReferencePolicy: ReferencePolicy{TransactionRefUnique: true, InvoiceReferencesUnique: true, InvoiceFallbackAllowed: true}}); !errors.Is(err, ErrNamespaceInvalid) {
		t.Fatalf("active identity policy changed in place: %v", err)
	}
	wrongOwner := input
	wrongOwner.NamespaceID = "00000000-0000-0000-0000-000000000099"
	wrongOwner.BusinessSourceIdentity += "-other"
	wrongOwner.OwnerUserID = 1013
	if _, err := svc.Create(ctx, wrongOwner); !errors.Is(err, ErrNamespaceInvalid) {
		t.Fatalf("account namespace accepted mismatched owner: %v", err)
	}
}

func TestXLSXCapturePersistsPrivateSnapshotAndAudit(t *testing.T) {
	dsn := os.Getenv("IMPORT_ISOLATED_TEST_DSN")
	if dsn == "" {
		t.Skip("set IMPORT_ISOLATED_TEST_DSN for a dedicated synthetic schema")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil || !strings.HasSuffix(cfg.DBName, "_testing") {
		t.Fatal("test requires the dedicated transaction_import_testing schema")
	}
	cfg.ParseTime = true
	conn, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	d := &db.DB{DB: conn}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	actorID, agentID := int64(1), int64(10)
	actor := &auth.User{ID: actorID, AgentID: &agentID, Status: "active", Role: "super_admin"}
	service := NamespaceService{DB: d, Actor: actor}
	suffix := sha256.Sum256([]byte(time.Now().UTC().Format(time.RFC3339Nano)))
	input := NamespaceCreateInput{
		NamespaceID: fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", suffix[:4], suffix[4:6], suffix[6:8], suffix[8:10], suffix[10:16]),
		DisplayName: "Capture fixture", BusinessSourceIdentity: fmt.Sprintf("capture-%x", suffix), ScopeKind: "agent", ScopeID: 10,
		OwnerUserID: 10, AuthorizedUserIDs: []uint64{1}, ReferencePolicy: ReferencePolicy{TransactionRefUnique: true},
	}
	ns, err := service.Create(ctx, input)
	if err != nil {
		t.Fatal(err)
	}

	fixture, err := os.ReadFile("../../../docs/design-artifacts/IMPORT-IMPLEMENTATION-PLAN-001/references/template/PrimeClassy-Import-Template-Example.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	capture := XLSXCaptureService{DB: d, Actor: actor, Namespaces: &service, Snapshots: SnapshotStore{PrivateRoot: root}}
	preparedCapture, err := capture.CapturePreparedAtVersion(ctx, ns.NamespaceID, ns.ConfigVersion, fixture)
	if err != nil {
		t.Fatal(err)
	}
	batch := preparedCapture.Batch
	if preparedCapture.Mapping.Version == "" || len(preparedCapture.Prepared) != 8 || len(preparedCapture.StructuralIssues) != 0 {
		t.Fatalf("prepared capture mapping=%q orders=%d issues=%+v", preparedCapture.Mapping.Version, len(preparedCapture.Prepared), preparedCapture.StructuralIssues)
	}

	// Invalid source contracts must fail before snapshot, batch, or audit persistence.
	invalidFixture := invalidIdentityWorkbook(t, fixture)
	var beforeBatches, beforeEvents, beforeSnapshots int
	if err := d.QueryRowContext(ctx, "SELECT COUNT(*) FROM transaction_import_batches").Scan(&beforeBatches); err != nil {
		t.Fatal(err)
	}
	if err := d.QueryRowContext(ctx, "SELECT COUNT(*) FROM transaction_import_events").Scan(&beforeEvents); err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(root); err != nil {
		t.Fatal(err)
	} else {
		beforeSnapshots = len(entries)
	}
	invalidResult, err := capture.CapturePreparedAtVersion(ctx, ns.NamespaceID, ns.ConfigVersion, invalidFixture)
	if err != nil || invalidResult == nil || len(invalidResult.StructuralIssues) == 0 {
		t.Fatalf("invalid source result=%+v err=%v", invalidResult, err)
	}
	var afterBatches, afterEvents int
	if err := d.QueryRowContext(ctx, "SELECT COUNT(*) FROM transaction_import_batches").Scan(&afterBatches); err != nil {
		t.Fatal(err)
	}
	if err := d.QueryRowContext(ctx, "SELECT COUNT(*) FROM transaction_import_events").Scan(&afterEvents); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if afterBatches != beforeBatches || afterEvents != beforeEvents || len(entries) != beforeSnapshots {
		t.Fatalf("invalid capture persisted data: batches %d→%d events %d→%d snapshots %d→%d", beforeBatches, afterBatches, beforeEvents, afterEvents, beforeSnapshots, len(entries))
	}
	if batch.State != BatchStateSourceCaptured || batch.NamespaceConfigVersion != ns.ConfigVersion || batch.SourceMedia != "xlsx" {
		t.Fatalf("unexpected persisted capture metadata: %+v", batch)
	}
	checksum := [32]byte{}
	copy(checksum[:], batch.SnapshotChecksum)
	stored, err := capture.Snapshots.Get(batch.SnapshotStorageKey, checksum)
	if err != nil {
		t.Fatal(err)
	}
	var source SourceWorkbook
	if err := json.Unmarshal(stored, &source); err != nil || len(source.Sheets) != 3 {
		t.Fatalf("snapshot source decode: sheets=%d err=%v", len(source.Sheets), err)
	}
	var eventCount int
	if err := d.QueryRowContext(ctx, "SELECT COUNT(*) FROM transaction_import_events WHERE batch_id=? AND event_type='source.captured'", batch.ID).Scan(&eventCount); err != nil || eventCount != 1 {
		t.Fatalf("capture audit count=%d err=%v", eventCount, err)
	}
	if _, err := service.Update(ctx, ns.NamespaceID, NamespaceUpdateInput{ExpectedVersion: ns.ConfigVersion, Status: "disabled"}); err != nil {
		t.Fatal(err)
	}
	if _, err := capture.CaptureAtVersion(ctx, ns.NamespaceID, ns.ConfigVersion, fixture); !errors.Is(err, ErrNamespaceNotActive) {
		t.Fatalf("disabled namespace capture error=%v", err)
	}
}

func invalidIdentityWorkbook(t *testing.T, original []byte) []byte {
	t.Helper()
	file, err := excelize.OpenReader(bytes.NewReader(original))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := file.SetCellValue("Pesanan", "A2", ""); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := file.Write(&out); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}
