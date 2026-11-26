package transactionimport

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/kmsitcomputer/primeclassy-go/internal/auth"
	"github.com/kmsitcomputer/primeclassy-go/internal/db"
)

var ErrExecutionPayload = errors.New("invalid transaction import execution payload")
var ErrTargetNeedsActor = errors.New("canonical target state requires an authorized actor")
var ErrPaymentDeclarationNeedsActor = errors.New("source payment declarations require canonical payment actor workflow")

// ConfirmedPayload binds the source row group and preview fingerprint to one actor
// and namespace version. The payload is kept on the private disk; the event table
// stores only its opaque key and checksum.
type ConfirmedPayload struct {
	ActorID          uint64          `json:"actor_id"`
	BatchID          uint64          `json:"batch_id"`
	ItemID           uint64          `json:"item_id"`
	NamespaceVersion uint64          `json:"namespace_version"`
	PreviewVersion   uint64          `json:"preview_version"`
	CanonicalDigest  string          `json:"canonical_digest"`
	Order            NormalizedOrder `json:"order"`
}

func (r *BatchRepository) SaveConfirmedPayload(ctx context.Context, batchID, itemID, actorID uint64, version uint64, digest [32]byte, order NormalizedOrder, store SnapshotStore) error {
	if batchID == 0 || itemID == 0 || actorID == 0 || version == 0 || len(order.Fields) == 0 || len(order.Details) == 0 {
		return ErrExecutionPayload
	}
	encoded, err := json.Marshal(ConfirmedPayload{ActorID: actorID, BatchID: batchID, ItemID: itemID, NamespaceVersion: version, PreviewVersion: 1, CanonicalDigest: hex.EncodeToString(digest[:]), Order: order})
	if err != nil {
		return err
	}
	keyDigest := sha256.Sum256([]byte(fmt.Sprintf("transaction-import-execution:%d:%d", batchID, itemID)))
	key := hex.EncodeToString(keyDigest[:16])
	checksum, err := store.PutAtKey(key, encoded)
	if err != nil {
		return err
	}
	if err = r.RecordExecutionPayload(ctx, batchID, itemID, actorID, ExecutionPayloadRef{StorageKey: key, Checksum: hex.EncodeToString(checksum[:])}); err != nil {
		return err
	}
	return nil
}

type CanonicalOrderCreator func(context.Context, *auth.User, Batch, Item, ConfirmedPayload) (uint64, error)

// ExecutionWorker consumes confirmed, durable items. Canonical creation must use
// the supplied stable identity for its own idempotency; a new lease after a crash
// may safely call the same command again to resolve commit ambiguity.
type ExecutionWorker struct {
	DB          *db.DB
	Snapshots   SnapshotStore
	Owner       string
	Lease       time.Duration
	CreateOrder CanonicalOrderCreator
}

func canonicalCreateNeedsActor(orderID uint64, err error) bool {
	return orderID > 0 && (errors.Is(err, ErrTargetNeedsActor) || errors.Is(err, ErrPaymentDeclarationNeedsActor))
}

// reconciledOrderNeedsActor keeps a commit-ambiguous import from being marked
// complete when the canonical order exists but one of the source's requested
// target states still needs a canonical follow-up workflow. Reconciliation
// must never infer payment/shipment completion from the source declaration.
func reconciledOrderNeedsActor(payload ConfirmedPayload, orderStatus, paymentStatus string) bool {
	if len(payload.Order.Payments) > 0 {
		return true
	}
	fields := payload.Order.Fields
	if target := strings.TrimSpace(fields["target_order_status"].Normalized); target != "" && target != orderStatus {
		return true
	}
	if target := strings.TrimSpace(fields["target_payment_status"].Normalized); target != "" && target != paymentStatus {
		return true
	}
	if target := strings.TrimSpace(fields["target_shipment_status"].Normalized); target != "" && target != "pending" {
		return true
	}
	return false
}

func (w *ExecutionWorker) ProcessNext(ctx context.Context) (bool, error) {
	if w.DB == nil {
		return false, ErrExecutionPayload
	}
	batchID, err := NewBatchRepository(w.DB).NextExecutableBatch(ctx)
	if err != nil || batchID == 0 {
		return false, err
	}
	return w.ProcessBatch(ctx, batchID)
}

type ReconciliationResult struct {
	ItemID         uint64  `json:"item_id"`
	Classification string  `json:"classification"`
	CanonicalOrder *uint64 `json:"canonical_order_id,omitempty"`
}

// ReconcileOccurrence proves whether the canonical idempotent order commit
// exists before allowing a retry or attaching the mapping.
func (w *ExecutionWorker) ReconcileOccurrence(ctx context.Context, batchID, itemID, actorID uint64) (ReconciliationResult, error) {
	repo := NewBatchRepository(w.DB)
	batch, err := repo.GetBatch(ctx, batchID)
	if err != nil {
		return ReconciliationResult{}, err
	}
	if batch.ConfirmedByUserID == nil || *batch.ConfirmedByUserID != actorID {
		return ReconciliationResult{}, ErrEntityNotFound
	}
	item, err := repo.GetItem(ctx, itemID)
	if err != nil || item.ScopeKind != batch.ScopeKind || item.ScopeID != batch.ScopeID || (item.ExecutionState != ItemStateReconciliationRequired && item.ExecutionState != ItemStateRetryableFailure && item.ExecutionState != ItemStateCreatingOrder) {
		return ReconciliationResult{}, ErrBatchConflict
	}
	refs, err := repo.ListExecutionPayloads(ctx, batchID)
	if err != nil {
		return ReconciliationResult{}, err
	}
	ref, ok := refs[itemID]
	if !ok {
		return ReconciliationResult{}, ErrExecutionPayload
	}
	checksumBytes, err := hex.DecodeString(ref.Checksum)
	if err != nil || len(checksumBytes) != 32 {
		return ReconciliationResult{}, ErrSnapshotIntegrity
	}
	var checksum [32]byte
	copy(checksum[:], checksumBytes)
	encoded, err := w.Snapshots.Get(ref.StorageKey, checksum)
	if err != nil {
		return ReconciliationResult{}, err
	}
	var payload ConfirmedPayload
	if json.Unmarshal(encoded, &payload) != nil || payload.BatchID != batchID || payload.ItemID != itemID || payload.ActorID != *batch.ConfirmedByUserID || payload.NamespaceVersion != batch.NamespaceConfigVersion {
		return ReconciliationResult{}, ErrSnapshotIntegrity
	}
	actor, err := auth.FindUserByID(ctx, w.DB, int64(actorID))
	if err != nil || actor.Status != "active" || !actor.IsRole("super_admin", "agen", "admin") {
		return ReconciliationResult{}, ErrEntityNotFound
	}
	ns, err := (&NamespaceService{DB: w.DB, Actor: actor}).Authorize(ctx, batch.BusinessNamespaceID)
	if err != nil || ns.ConfigVersion != payload.NamespaceVersion || ns.Status != "active" {
		return ReconciliationResult{}, ErrNamespaceConcurrency
	}
	itemInputs := ImportItemsFromOrders([]NormalizedOrder{payload.Order}, batch.ScopeKind, batch.ScopeID)
	resolved, err := (SQLCanonicalResolver{DB: w.DB}).ResolveOrder(ctx, itemInputs[0])
	if err != nil || len(resolved.Issues) > 0 || (SQLCanonicalResolver{DB: w.DB}).ValidateScopePolicy(actor, batch.ScopeKind, batch.ScopeID, resolved.Buyer) != nil {
		return ReconciliationResult{}, ErrCanonicalValidationUnavailable
	}
	digest, err := FingerprintCanonicalResolvedOrder(payload.Order, resolved.Buyer, resolved.Lines, resolved.ResolvedPaymentMethodCode)
	if err != nil || !bytes.Equal(digest[:], item.CanonicalPayloadFingerprint) || hex.EncodeToString(digest[:]) != payload.CanonicalDigest {
		return ReconciliationResult{}, ErrNamespaceConcurrency
	}
	key := "import:" + hex.EncodeToString(item.IdentityDigest)
	var orderID, agentID int64
	var orderStatus, paymentStatus string
	var consumerID, crmCustomerID sql.NullInt64
	err = w.DB.QueryRowContext(ctx, `SELECT id,agent_id,konsumen_id,crm_customer_id,status,payment_status FROM orders WHERE idempotency_key=?`, key).Scan(&orderID, &agentID, &consumerID, &crmCustomerID, &orderStatus, &paymentStatus)
	if errors.Is(err, sql.ErrNoRows) {
		lease, leaseErr := (Repository{DB: w.DB}).ClaimLease(ctx, itemID, w.Owner, w.Lease)
		if leaseErr != nil {
			return ReconciliationResult{}, leaseErr
		}
		if err := w.markFailure(ctx, repo, lease, ItemStateRetryableFailure, nil, "reconciled_no_effect"); err != nil {
			return ReconciliationResult{}, err
		}
		return ReconciliationResult{ItemID: itemID, Classification: "no_effect_proven"}, nil
	}
	if err != nil {
		return ReconciliationResult{ItemID: itemID, Classification: "unresolved"}, err
	}
	if orderID <= 0 || uint64(agentID) != batch.ScopeID && batch.ScopeKind == "agent" ||
		(resolved.Buyer.Role == "crm" && (!crmCustomerID.Valid || crmCustomerID.Int64 != resolved.Buyer.ID)) ||
		(resolved.Buyer.Role != "crm" && (!consumerID.Valid || consumerID.Int64 != resolved.Buyer.ID)) {
		return ReconciliationResult{ItemID: itemID, Classification: "unresolved"}, ErrIdentityCollision
	}
	lease, err := (Repository{DB: w.DB}).ClaimLease(ctx, itemID, w.Owner, w.Lease)
	if err != nil {
		return ReconciliationResult{}, err
	}
	orderKey := uint64(orderID)
	state := ItemStateOrderCreated
	if reconciledOrderNeedsActor(payload, orderStatus, paymentStatus) {
		state = ItemStateAwaitingActor
	}
	step := "reconciled_order_created"
	if state == ItemStateAwaitingActor {
		step = "reconciled_canonical_handoff_pending"
	}
	if err := w.markFailure(ctx, repo, lease, state, &orderKey, step); err != nil {
		return ReconciliationResult{}, err
	}
	return ReconciliationResult{ItemID: itemID, Classification: "reconciled_created", CanonicalOrder: &orderKey}, nil
}

func (w *ExecutionWorker) ProcessBatch(ctx context.Context, batchID uint64) (bool, error) {
	if w.DB == nil || batchID == 0 || w.Owner == "" || w.CreateOrder == nil {
		return false, ErrExecutionPayload
	}
	if w.Lease <= 0 {
		w.Lease = 2 * time.Minute
	}
	repo := NewBatchRepository(w.DB)
	batch, err := repo.GetBatch(ctx, batchID)
	if err != nil {
		return false, err
	}
	if batch.State != BatchStateConfirmed && batch.State != BatchStateProcessing {
		return false, ErrBatchNotConfirmable
	}
	refs, err := repo.ListExecutionPayloads(ctx, batchID)
	if err != nil {
		return false, err
	}
	items, err := repo.ListItemsByBatch(ctx, batchID, 0, 1000)
	if err != nil {
		return false, err
	}
	if err = repo.SetBatchState(ctx, batchID, BatchStateProcessing); err != nil {
		return false, err
	}
	processed := false
	for _, item := range items {
		if item.ExecutionState != ItemStateReady && item.ExecutionState != ItemStateCreatingOrder {
			continue
		}
		ref, ok := refs[item.ID]
		if !ok {
			return processed, fmt.Errorf("%w: no durable payload for item %d", ErrExecutionPayload, item.ID)
		}
		lease, err := (Repository{DB: w.DB}).ClaimLease(ctx, item.ID, w.Owner, w.Lease)
		if err != nil {
			if errors.Is(err, ErrLeaseUnavailable) {
				continue
			}
			return processed, err
		}
		checksumBytes, err := hex.DecodeString(ref.Checksum)
		if err != nil || len(checksumBytes) != 32 {
			return processed, w.markFailure(ctx, repo, lease, ItemStateReconciliationRequired, nil, "payload_integrity")
		}
		var checksum [32]byte
		copy(checksum[:], checksumBytes)
		encoded, err := w.Snapshots.Get(ref.StorageKey, checksum)
		if err != nil {
			return processed, w.markFailure(ctx, repo, lease, ItemStateReconciliationRequired, nil, "payload_integrity")
		}
		var payload ConfirmedPayload
		if json.Unmarshal(encoded, &payload) != nil || payload.BatchID != batchID || payload.ItemID != item.ID || payload.ActorID != batch.CreatedByUserID || payload.NamespaceVersion != batch.NamespaceConfigVersion {
			return processed, w.markFailure(ctx, repo, lease, ItemStateReconciliationRequired, nil, "payload_binding")
		}
		actor, err := auth.FindUserByID(ctx, w.DB, int64(payload.ActorID))
		if err != nil || actor.Status != "active" || !actor.IsRole("super_admin", "agen", "admin") {
			if err == nil {
				err = auth.ErrUserNotFound
			}
			return processed, w.markFailure(ctx, repo, lease, ItemStateTerminalFailure, nil, "actor_unavailable")
		}
		orderID, createErr, renewErr := w.createOrderWithLeaseRenewal(ctx, lease, actor, *batch, item, payload)
		if renewErr != nil {
			// The creator may have crossed a commit boundary before the lease was
			// lost. Leave the item fenced for reconciliation instead of recording
			// a retry state from a stale worker.
			return processed, renewErr
		}
		if createErr != nil {
			if canonicalCreateNeedsActor(orderID, createErr) {
				if markErr := w.markFailure(ctx, repo, lease, ItemStateAwaitingActor, &orderID, "canonical_target_transition_pending"); markErr != nil {
					return processed, errors.Join(createErr, markErr)
				}
				processed = true
				continue
			}
			// A replay uses the same canonical idempotency key. Transient and ambiguous
			// commits remain retryable; the creator must classify permanent policy errors.
			state := ItemStateRetryableFailure
			if errors.Is(createErr, ErrEntityNotFound) || errors.Is(createErr, ErrValidationFailed) {
				state = ItemStateTerminalFailure
			}
			if markErr := w.markFailure(ctx, repo, lease, state, nil, "canonical_order_create"); markErr != nil {
				return processed, errors.Join(createErr, markErr)
			}
			processed = true
			continue
		}
		if orderID == 0 {
			return processed, w.markFailure(ctx, repo, lease, ItemStateReconciliationRequired, nil, "canonical_order_missing_id")
		}
		state := ItemStateOrderCreated
		step := "order_created"
		if len(payload.Order.Payments) > 0 {
			state = ItemStateAwaitingActor
			step = "payment_handoff_pending"
		}
		if err := w.markFailure(ctx, repo, lease, state, &orderID, step); err != nil {
			return processed, err
		}
		processed = true
	}
	if err := w.refreshBatchState(ctx, repo, batchID); err != nil {
		return processed, err
	}
	return processed, nil
}

func (w *ExecutionWorker) createOrderWithLeaseRenewal(ctx context.Context, lease Lease, actor *auth.User, batch Batch, item Item, payload ConfirmedPayload) (uint64, error, error) {
	operationCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	interval := w.Lease / 3
	if interval <= 0 {
		interval = time.Second
	}
	stop := make(chan struct{})
	finished := make(chan struct{})
	renewed := make(chan error, 1)
	go func() {
		defer close(finished)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-operationCtx.Done():
				return
			case <-ticker.C:
				if err := (Repository{DB: w.DB}).RenewLease(operationCtx, lease, w.Lease); err != nil {
					select {
					case renewed <- err:
					default:
					}
					cancel()
					return
				}
			}
		}
	}()
	orderID, createErr := w.CreateOrder(operationCtx, actor, batch, item, payload)
	close(stop)
	<-finished
	select {
	case renewErr := <-renewed:
		return orderID, createErr, renewErr
	default:
		return orderID, createErr, nil
	}
}

func (w *ExecutionWorker) markFailure(ctx context.Context, repo *BatchRepository, lease Lease, state ItemState, orderID *uint64, step string) error {
	return w.DB.Tx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		return repo.UpdateItemExecution(ctx, tx, lease, state, orderID, step)
	})
}

func (w *ExecutionWorker) refreshBatchState(ctx context.Context, repo *BatchRepository, batchID uint64) error {
	var total, complete, pending, failed, awaiting int
	err := w.DB.QueryRowContext(ctx, `SELECT COUNT(*),COALESCE(SUM(execution_state IN ('order_created','awaiting_actor','target_reached')),0),COALESCE(SUM(execution_state IN ('ready','creating_order','retryable_failure')),0),COALESCE(SUM(execution_state IN ('terminal_failure','conflict','reconciliation_required')),0),COALESCE(SUM(execution_state='awaiting_actor'),0) FROM transaction_import_items WHERE id IN (SELECT identity_id FROM transaction_import_events WHERE batch_id=? AND event_type='source_occurrence' AND identity_id IS NOT NULL)`, batchID).Scan(&total, &complete, &pending, &failed, &awaiting)
	if err != nil {
		return err
	}
	if total == 0 || pending > 0 {
		return nil
	}
	state := BatchStateCompleted
	if failed > 0 || complete < total || awaiting > 0 {
		state = BatchStateCompletedWithAttn
	}
	return repo.SetBatchState(ctx, batchID, state)
}
