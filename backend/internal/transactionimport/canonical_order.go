package transactionimport

import (
	"context"
	"encoding/hex"
	"errors"
	"math"
	"strconv"
	"strings"

	"github.com/kmsitcomputer/primeclassy-go/internal/auth"
	"github.com/kmsitcomputer/primeclassy-go/internal/checkout"
	"github.com/kmsitcomputer/primeclassy-go/internal/config"
	"github.com/kmsitcomputer/primeclassy-go/internal/db"
	"github.com/kmsitcomputer/primeclassy-go/internal/orders"
)

type importedOrderLifecycle interface {
	UpdateStatus(context.Context, orders.UpdateStatusInput) (*orders.Order, error)
	Cancel(context.Context, orders.CancelInput) (*orders.Order, error)
}

// applyCanonicalOrderTarget performs only transitions already exposed by the
// canonical order lifecycle. Targets requiring a return workflow remain a
// durable actor handoff; no target is written directly to order tables.
func applyCanonicalOrderTarget(ctx context.Context, lifecycle importedOrderLifecycle, actor *auth.User, order *orders.Order, fields map[string]FieldValue, paymentEventsPending bool) (*orders.Order, bool) {
	target := strings.TrimSpace(fields["target_order_status"].Normalized)
	if target == "" || order == nil || order.Status == target {
		return order, false
	}
	if target == "dibatalkan" && paymentEventsPending {
		// Finance must reconcile source payment declarations before cancellation:
		// canonical payment verification rejects cancelled orders, and Import may
		// not convert an unverified declaration into a refund or collected payment.
		return order, true
	}
	switch target {
	case "dibatalkan":
		reason := strings.TrimSpace(fields["source_order_notes"].Normalized)
		if reason == "" {
			reference := strings.TrimSpace(fields["source_transaction_ref"].Normalized)
			if reference == "" {
				reference = strings.TrimSpace(fields["source_invoice_ref"].Normalized)
			}
			reason = "Pembatalan diminta melalui target Import Transaksi"
			if reference != "" {
				reason += " (referensi sumber: " + reference + ")"
			}
		}
		cancelled, err := lifecycle.Cancel(ctx, orders.CancelInput{ActorID: actor.ID, ActorRole: actor.Role, OrderID: order.ID, Reason: reason})
		if err != nil || cancelled == nil {
			return order, true
		}
		return cancelled, cancelled.Status != target
	case "pengembalian", "kembali":
		// Return eligibility, pickup, inspection, restock and refund are
		// separate canonical actor workflows; Import cannot synthesize them.
		return order, true
	case "diterima":
		// A newly created canonical order is already in the accepted state.
		return order, order.Status != target
	case "diproses", "dikirim", "terkirim":
		// Advance only as far as requested. Each step is an explicit canonical
		// lifecycle call so all role, payment, stock and delivery guards apply.
		states := []string{"diterima", "diproses", "dikirim", "terkirim"}
		currentIndex, targetIndex := -1, -1
		for i, state := range states {
			if state == order.Status {
				currentIndex = i
			}
			if state == target {
				targetIndex = i
			}
		}
		if currentIndex < 0 || targetIndex < 0 {
			return order, true
		}
		if currentIndex >= targetIndex {
			return order, currentIndex != targetIndex
		}
		for nextIndex := currentIndex + 1; nextIndex <= targetIndex; nextIndex++ {
			next := states[nextIndex]
			updated, err := lifecycle.UpdateStatus(ctx, orders.UpdateStatusInput{ActorID: actor.ID, ActorRole: actor.Role, OrderID: order.ID, NewStatus: next})
			if err != nil || updated == nil {
				return order, true
			}
			order = updated
		}
		return order, order.Status != target
	default:
		return order, true
	}
}

// CanonicalOrderCreator re-resolves the confirmed source immediately before
// writing and delegates every domain effect to orders.Service.
func NewCanonicalOrderCreator(database *db.DB, cfg config.Config) CanonicalOrderCreator {
	return func(ctx context.Context, actor *auth.User, batch Batch, item Item, payload ConfirmedPayload) (uint64, error) {
		if actor == nil || actor.Status != "active" || payload.ActorID != uint64(actor.ID) || payload.BatchID != batch.ID || payload.ItemID != item.ID || payload.NamespaceVersion != batch.NamespaceConfigVersion {
			return 0, ErrEntityNotFound
		}
		namespaces := &NamespaceService{DB: database, Actor: actor}
		ns, err := namespaces.Authorize(ctx, batch.BusinessNamespaceID)
		if err != nil || ns.ConfigVersion != payload.NamespaceVersion || ns.Status != "active" {
			return 0, ErrNamespaceConcurrency
		}
		if batch.ScopeKind != "agent" || batch.ScopeID == 0 || !actor.IsRole("super_admin", "agen", "admin") ||
			(!actor.IsRole("super_admin") && (actor.AgentID == nil || uint64(*actor.AgentID) != batch.ScopeID)) {
			return 0, ErrEntityNotFound
		}
		itemInput := ImportItemsFromOrders([]NormalizedOrder{payload.Order}, batch.ScopeKind, batch.ScopeID)
		if len(itemInput) != 1 {
			return 0, ErrExecutionPayload
		}
		resolved, err := (SQLCanonicalResolver{DB: database}).ResolveOrder(ctx, itemInput[0])
		if err != nil || len(resolved.Issues) > 0 || len(resolved.Lines) != len(payload.Order.Details) || resolved.ResolvedPaymentMethodCode == "" {
			return 0, ErrCanonicalValidationUnavailable
		}
		if err := (SQLCanonicalResolver{DB: database}).ValidateScopePolicy(actor, batch.ScopeKind, batch.ScopeID, resolved.Buyer); err != nil {
			return 0, err
		}
		digest, err := FingerprintCanonicalResolvedOrder(payload.Order, resolved.Buyer, resolved.Lines, resolved.ResolvedPaymentMethodCode)
		if err != nil || !bytesEqualHex(item.CanonicalPayloadFingerprint, payload.CanonicalDigest) || !bytesEqualHex(item.CanonicalPayloadFingerprint, hex.EncodeToString(digest[:])) {
			return 0, ErrNamespaceConcurrency
		}
		// Target states remain an intent only; the canonical service owns their
		// reachable transitions after creation and external fulfillment evidence.
		lines := make([]orders.Line, 0, len(payload.Order.Details))
		for i, detail := range payload.Order.Details {
			quantity, parseErr := strconv.Atoi(detail["quantity"].Normalized)
			if parseErr != nil || quantity <= 0 {
				return 0, ErrValidationFailed
			}
			lines = append(lines, orders.Line{ProductID: resolved.Lines[i].ProductID, ProductVariationID: resolved.Lines[i].VariationID, Quantity: quantity})
		}
		fields := payload.Order.Fields
		if resolved.Buyer.Role == "crm" && strings.TrimSpace(fields["address_id"].Normalized) != "" {
			return 0, ErrValidationFailed
		}
		idempotency := "import:" + hex.EncodeToString(item.IdentityDigest)
		if len(idempotency) > 100 {
			return 0, ErrExecutionPayload
		}
		var dp *float64
		if raw := strings.TrimSpace(fields["dp_amount"].Normalized); raw != "" {
			value, parseErr := strconv.ParseFloat(raw, 64)
			if parseErr != nil || math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
				return 0, ErrValidationFailed
			}
			dp = &value
		}
		var latitude, longitude *float64
		if v := strings.TrimSpace(fields["latitude"].Normalized); v != "" {
			parsed, parseErr := strconv.ParseFloat(v, 64)
			if parseErr != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) || parsed < -90 || parsed > 90 {
				return 0, ErrValidationFailed
			}
			latitude = &parsed
		}
		if v := strings.TrimSpace(fields["longitude"].Normalized); v != "" {
			parsed, parseErr := strconv.ParseFloat(v, 64)
			if parseErr != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) || parsed < -180 || parsed > 180 {
				return 0, ErrValidationFailed
			}
			longitude = &parsed
		}
		var deliveryDate *string
		if value := strings.TrimSpace(fields["delivery_date"].Normalized); value != "" {
			deliveryDate = &value
		}
		var shippingMethod *string
		if value := strings.TrimSpace(fields["shipping_method"].Normalized); value != "" {
			shippingMethod = &value
		}
		voucherCode := importStringPointer(strings.TrimSpace(fields["voucher_code"].Normalized))
		var addressID *int64
		if value := strings.TrimSpace(fields["address_id"].Normalized); value != "" {
			parsed, parseErr := strconv.ParseInt(value, 10, 64)
			if parseErr != nil || parsed <= 0 {
				return 0, ErrValidationFailed
			}
			addressID = &parsed
		}
		service := &orders.Service{Database: database, AppKey: cfg.AppKey, Shipping: cfg.Shipping, Messages: func(key string, _ ...string) string { return key }}
		var expectedSales, expectedKorsal *int64
		if value := strings.TrimSpace(fields["expected_sales_ref"].Normalized); value != "" {
			parsed, parseErr := strconv.ParseInt(value, 10, 64)
			if parseErr != nil || parsed <= 0 {
				return 0, ErrValidationFailed
			}
			expectedSales = &parsed
		}
		if value := strings.TrimSpace(fields["expected_korsal_ref"].Normalized); value != "" {
			parsed, parseErr := strconv.ParseInt(value, 10, 64)
			if parseErr != nil || parsed <= 0 {
				return 0, ErrValidationFailed
			}
			expectedKorsal = &parsed
		}
		importPaymentRef := ""
		for _, declaration := range payload.Order.Payments {
			kind := declaration["event_type"].Normalized
			if kind == "initial_payment" || kind == "down_payment" || kind == "cod_collection" {
				importPaymentRef = declaration["source_payment_ref"].Normalized
				break
			}
		}
		input := orders.Input{ActorID: actor.ID, Lines: lines, Destination: checkout.Destination{AddressID: addressID, RecipientName: importStringPointer(fields["recipient_name"].Normalized), RecipientPhone: importStringPointer(fields["recipient_phone"].Normalized), AddressLine: importStringPointer(fields["address_line"].Normalized), ProvinceID: importStringPointer(fields["province_id"].Normalized), RegencyID: importStringPointer(fields["regency_id"].Normalized), DistrictID: importStringPointer(fields["district_id"].Normalized), VillageID: importStringPointer(fields["village_id"].Normalized), PostalCode: importStringPointer(fields["postal_code"].Normalized), Latitude: latitude, Longitude: longitude}, PaymentMethodCode: resolved.ResolvedPaymentMethodCode, VoucherCode: voucherCode, DeliveryDate: deliveryDate, IdempotencyKey: idempotency, OrderItemIdempotencyKey: idempotency, OrderItemFingerprint: hex.EncodeToString(item.CanonicalPayloadFingerprint), ShippingMethod: shippingMethod, DPAmount: dp, ImportSourcePaymentRef: importPaymentRef, ImportAttribution: &orders.ImportAttribution{ExpectedSalesID: expectedSales, ExpectedKorsalID: expectedKorsal}}
		var created *orders.Order
		if batch.ScopeID > uint64(^uint64(0)>>1) || actor.AgentID != nil && *actor.AgentID <= 0 {
			return 0, ErrEntityNotFound
		}
		var actorAgentID *int64
		if actor.AgentID != nil {
			actorAgentID = actor.AgentID
		}
		var buyerID, crmID int64
		if resolved.Buyer.Role == "crm" {
			crmID = resolved.Buyer.CRMCustomerID
		} else {
			buyerID = resolved.Buyer.ID
		}
		created, _, err = service.CreateImported(ctx, input, actor.Role, actorAgentID, int64(batch.ScopeID), buyerID, crmID)
		if err != nil {
			if errors.Is(err, orders.ErrOrderNotFound) {
				return 0, ErrEntityNotFound
			}
			var problem *checkout.Problem
			if errors.As(err, &problem) && problem.Status >= 400 && problem.Status < 500 {
				return 0, errors.Join(ErrValidationFailed, err)
			}
			return 0, err
		}
		if created == nil || created.ID <= 0 {
			return 0, ErrCanonicalValidationUnavailable
		}
		created, pending := applyCanonicalOrderTarget(ctx, service, actor, created, fields, len(payload.Order.Payments) > 0)
		if target := strings.TrimSpace(fields["target_payment_status"].Normalized); target != "" {
			var actual string
			if err := database.QueryRowContext(ctx, `SELECT payment_status FROM orders WHERE id=?`, created.ID).Scan(&actual); err != nil {
				return 0, err
			}
			if actual != target {
				pending = true
			}
		}
		if len(payload.Order.Payments) > 0 {
			pending = true
		}
		if target := strings.TrimSpace(fields["target_shipment_status"].Normalized); target != "" && target != "pending" {
			pending = true // Shipment requires dispatch assignment/evidence in canonical workflow.
		}
		if pending {
			// Surface the durable canonical order for authorized office follow-up.
			return uint64(created.ID), ErrTargetNeedsActor
		}
		return uint64(created.ID), nil
	}
}

func bytesEqualHex(value []byte, encoded string) bool { return hex.EncodeToString(value) == encoded }

func importStringPointer(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}
