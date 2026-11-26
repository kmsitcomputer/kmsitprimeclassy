package transactionimport

import (
	"context"
	"errors"
	"testing"

	"github.com/kmsitcomputer/primeclassy-go/internal/auth"
	"github.com/kmsitcomputer/primeclassy-go/internal/orders"
)

type fakeImportedOrderLifecycle struct {
	updated   []string
	cancelled *orders.CancelInput
	updateErr error
	cancelErr error
}

func (f *fakeImportedOrderLifecycle) UpdateStatus(_ context.Context, in orders.UpdateStatusInput) (*orders.Order, error) {
	f.updated = append(f.updated, in.NewStatus)
	if f.updateErr != nil {
		return nil, f.updateErr
	}
	return &orders.Order{ID: in.OrderID, Status: in.NewStatus}, nil
}

func (f *fakeImportedOrderLifecycle) Cancel(_ context.Context, in orders.CancelInput) (*orders.Order, error) {
	f.cancelled = &in
	if f.cancelErr != nil {
		return nil, f.cancelErr
	}
	return &orders.Order{ID: in.OrderID, Status: "dibatalkan"}, nil
}

func TestApplyCanonicalOrderTargetUsesLifecycleAndPreservesActorHandoffs(t *testing.T) {
	actor := &auth.User{ID: 41, Role: "agen"}
	t.Run("skip current state and advance only through canonical transitions", func(t *testing.T) {
		lifecycle := &fakeImportedOrderLifecycle{}
		result, pending := applyCanonicalOrderTarget(context.Background(), lifecycle, actor, &orders.Order{ID: 9, Status: "diproses"}, map[string]FieldValue{"target_order_status": {Normalized: "terkirim"}}, false)
		if pending || result.Status != "terkirim" || len(lifecycle.updated) != 2 || lifecycle.updated[0] != "dikirim" || lifecycle.updated[1] != "terkirim" {
			t.Fatalf("result=%+v pending=%v transitions=%v", result, pending, lifecycle.updated)
		}
	})
	t.Run("stop at requested intermediate state", func(t *testing.T) {
		lifecycle := &fakeImportedOrderLifecycle{}
		result, pending := applyCanonicalOrderTarget(context.Background(), lifecycle, actor, &orders.Order{ID: 90, Status: "diterima"}, map[string]FieldValue{"target_order_status": {Normalized: "diproses"}}, false)
		if pending || result.Status != "diproses" || len(lifecycle.updated) != 1 || lifecycle.updated[0] != "diproses" {
			t.Fatalf("result=%+v pending=%v transitions=%v", result, pending, lifecycle.updated)
		}
	})
	t.Run("accepted target does not advance state", func(t *testing.T) {
		lifecycle := &fakeImportedOrderLifecycle{}
		result, pending := applyCanonicalOrderTarget(context.Background(), lifecycle, actor, &orders.Order{ID: 91, Status: "diterima"}, map[string]FieldValue{"target_order_status": {Normalized: "diterima"}}, false)
		if pending || result.Status != "diterima" || len(lifecycle.updated) != 0 {
			t.Fatalf("result=%+v pending=%v transitions=%v", result, pending, lifecycle.updated)
		}
	})
	t.Run("sent target advances only through processing to sent", func(t *testing.T) {
		lifecycle := &fakeImportedOrderLifecycle{}
		result, pending := applyCanonicalOrderTarget(context.Background(), lifecycle, actor, &orders.Order{ID: 92, Status: "diterima"}, map[string]FieldValue{"target_order_status": {Normalized: "dikirim"}}, false)
		if pending || result.Status != "dikirim" || len(lifecycle.updated) != 2 || lifecycle.updated[0] != "diproses" || lifecycle.updated[1] != "dikirim" {
			t.Fatalf("result=%+v pending=%v transitions=%v", result, pending, lifecycle.updated)
		}
	})
	t.Run("canonical transition refusal becomes actor handoff", func(t *testing.T) {
		lifecycle := &fakeImportedOrderLifecycle{updateErr: errors.New("canonical payment or dispatch guard")}
		result, pending := applyCanonicalOrderTarget(context.Background(), lifecycle, actor, &orders.Order{ID: 93, Status: "diterima"}, map[string]FieldValue{"target_order_status": {Normalized: "diproses"}}, false)
		if !pending || result.Status != "diterima" || len(lifecycle.updated) != 1 || lifecycle.updated[0] != "diproses" {
			t.Fatalf("result=%+v pending=%v transitions=%v", result, pending, lifecycle.updated)
		}
	})
	t.Run("already later than requested target is handed off without reverse transition", func(t *testing.T) {
		lifecycle := &fakeImportedOrderLifecycle{}
		result, pending := applyCanonicalOrderTarget(context.Background(), lifecycle, actor, &orders.Order{ID: 94, Status: "terkirim"}, map[string]FieldValue{"target_order_status": {Normalized: "diproses"}}, false)
		if !pending || result.Status != "terkirim" || len(lifecycle.updated) != 0 {
			t.Fatalf("result=%+v pending=%v transitions=%v", result, pending, lifecycle.updated)
		}
	})
	t.Run("cancel through canonical cancellation command with source reason", func(t *testing.T) {
		lifecycle := &fakeImportedOrderLifecycle{}
		result, pending := applyCanonicalOrderTarget(context.Background(), lifecycle, actor, &orders.Order{ID: 10, Status: "diproses"}, map[string]FieldValue{
			"target_order_status": {Normalized: "dibatalkan"}, "source_order_notes": {Normalized: "Permintaan pembatalan sintetis"},
		}, false)
		if pending || result.Status != "dibatalkan" || lifecycle.cancelled == nil || lifecycle.cancelled.OrderID != 10 || lifecycle.cancelled.Reason != "Permintaan pembatalan sintetis" {
			t.Fatalf("result=%+v pending=%v cancel=%+v", result, pending, lifecycle.cancelled)
		}
	})
	t.Run("return targets remain canonical actor handoffs", func(t *testing.T) {
		lifecycle := &fakeImportedOrderLifecycle{}
		result, pending := applyCanonicalOrderTarget(context.Background(), lifecycle, actor, &orders.Order{ID: 11, Status: "terkirim"}, map[string]FieldValue{"target_order_status": {Normalized: "pengembalian"}}, false)
		if !pending || result.Status != "terkirim" || len(lifecycle.updated) != 0 || lifecycle.cancelled != nil {
			t.Fatalf("result=%+v pending=%v transitions=%v cancel=%+v", result, pending, lifecycle.updated, lifecycle.cancelled)
		}
	})
	t.Run("cancel with declared payments remains eligible for Finance handoff", func(t *testing.T) {
		lifecycle := &fakeImportedOrderLifecycle{}
		original := &orders.Order{ID: 12, Status: "diterima"}
		result, pending := applyCanonicalOrderTarget(context.Background(), lifecycle, actor, original, map[string]FieldValue{"target_order_status": {Normalized: "dibatalkan"}}, true)
		if !pending || result != original || result.Status != "diterima" || lifecycle.cancelled != nil {
			t.Fatalf("result=%+v pending=%v cancel=%+v", result, pending, lifecycle.cancelled)
		}
	})
}

func TestCanonicalCreateActorHandoffClassification(t *testing.T) {
	for _, tc := range []struct {
		name    string
		orderID uint64
		err     error
		want    bool
	}{
		{"target transition needs actor", 71, ErrTargetNeedsActor, true},
		{"payment declaration needs actor", 72, ErrPaymentDeclarationNeedsActor, true},
		{"wrapped target transition", 73, errors.Join(ErrTargetNeedsActor, errors.New("pending")), true},
		{"no canonical order id", 0, ErrTargetNeedsActor, false},
		{"permanent validation", 74, ErrValidationFailed, false},
		{"transient error", 75, errors.New("database unavailable"), false},
		{"nil error", 76, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := canonicalCreateNeedsActor(tc.orderID, tc.err); got != tc.want {
				t.Fatalf("canonicalCreateNeedsActor(%d, %v)=%v, want %v", tc.orderID, tc.err, got, tc.want)
			}
		})
	}
}

func TestReconciledOrderNeedsActorForUnmetCanonicalTargets(t *testing.T) {
	tests := []struct {
		name          string
		fields        map[string]FieldValue
		payments      []map[string]FieldValue
		orderStatus   string
		paymentStatus string
		want          bool
	}{
		{name: "no requested targets", orderStatus: "diterima", paymentStatus: "unpaid"},
		{name: "order target already reached", fields: map[string]FieldValue{"target_order_status": {Normalized: "diproses"}}, orderStatus: "diproses", paymentStatus: "unpaid"},
		{name: "order target still pending", fields: map[string]FieldValue{"target_order_status": {Normalized: "terkirim"}}, orderStatus: "diproses", paymentStatus: "paid", want: true},
		{name: "payment target already reached", fields: map[string]FieldValue{"target_payment_status": {Normalized: "paid"}}, orderStatus: "diterima", paymentStatus: "paid"},
		{name: "payment target is not payment evidence", fields: map[string]FieldValue{"target_payment_status": {Normalized: "paid"}}, orderStatus: "diterima", paymentStatus: "unpaid", want: true},
		{name: "shipment target requires canonical dispatch evidence", fields: map[string]FieldValue{"target_shipment_status": {Normalized: "delivered"}}, orderStatus: "terkirim", paymentStatus: "paid", want: true},
		{name: "payment declaration always hands off", payments: []map[string]FieldValue{{"amount": {Normalized: "1.00"}}}, orderStatus: "diterima", paymentStatus: "unpaid", want: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			payload := ConfirmedPayload{Order: NormalizedOrder{Fields: tc.fields, Payments: tc.payments}}
			if got := reconciledOrderNeedsActor(payload, tc.orderStatus, tc.paymentStatus); got != tc.want {
				t.Fatalf("reconciledOrderNeedsActor()=%v want %v", got, tc.want)
			}
		})
	}
}
