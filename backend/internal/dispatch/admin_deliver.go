package dispatch

// Admin "Diproses -> Terkirim" in ONE atomic unit (Owner decision 2026-12-21).
//
// The order state machine deliberately has no processed->delivered jump, and this does not add one. It runs the
// EXISTING lifecycle for every open shipment of the order — courier assignment, handover (dikirim), delivery
// (terkirim) — through the same primitives the Koordinator/Kurir flow uses (assignCourierInTx, transition), on
// one transaction. That keeps, by construction: Sub reservation consumption + ledger rows, historical coverage,
// courier commissions, ApproveIfSettled, shipment aggregates, order status recompute and notifications. All
// prerequisites those primitives enforce (accepted receipt coverage, open refusals, expedition rules, SC-03)
// still apply and are surfaced as the same clear 422s; nothing is fabricated and nothing is partially applied.
//
// self_sub shipments keep their own executor (the Sub owner): the Admin records the administrative delivery and
// is never substituted for, nor assigns a general courier to, a self_sub shipment.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// AdminDeliverInput is the Admin form: the actual delivery date and the courier who delivered.
type AdminDeliverInput struct {
	OrderID        int64
	DeliveredOn    string // YYYY-MM-DD, business date in Asia/Jakarta
	CourierID      int64  // couriers.id (0 when ExecutorUserID is used or every shipment already has its courier)
	ExecutorUserID int64  // SKS/KKS executor user (alternative to CourierID, as in the assign endpoint)
}

var jakarta = func() *time.Location {
	loc, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		return time.FixedZone("WIB", 7*3600)
	}
	return loc
}()

// AdminMarkOrderDelivered completes an order the Admin is recording as delivered. Returns the order id.
func (s *Service) AdminMarkOrderDelivered(ctx context.Context, a Actor, in AdminDeliverInput) (int64, error) {
	if a.Role != "admin" || a.Status != "active" {
		return 0, &DomainError{Status: 404, Message: ""}
	}
	day, err := time.ParseInLocation("2006-01-02", in.DeliveredOn, jakarta)
	if err != nil {
		return 0, &DomainError{Status: 422, Message: "Tanggal pengiriman aktual wajib diisi dengan format YYYY-MM-DD."}
	}
	if today := time.Now().In(jakarta).Format("2006-01-02"); in.DeliveredOn > today {
		return 0, &DomainError{Status: 422, Message: "Tanggal pengiriman aktual tidak boleh di masa depan."}
	}

	err = s.database.Tx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var agentID int64
		var status string
		var createdAt time.Time
		err := tx.QueryRowContext(ctx, `SELECT agent_id, status, created_at FROM orders WHERE id = ? FOR UPDATE`, in.OrderID).
			Scan(&agentID, &status, &createdAt)
		if errors.Is(err, sql.ErrNoRows) {
			return &DomainError{Status: 404, Message: ""}
		}
		if err != nil {
			return err
		}
		if agentID != a.AgentID {
			return &DomainError{Status: 404, Message: ""}
		}
		if status != "diproses" && status != "dikirim" {
			return &DomainError{Status: 422, Message: fmt.Sprintf(
				"Order berstatus \"%s\"; hanya order Diproses/Dikirim yang dapat dicatat terkirim.", status)}
		}
		// created_at is stored in UTC; the business date is the Jakarta calendar day.
		if in.DeliveredOn < createdAt.In(jakarta).Format("2006-01-02") {
			return &DomainError{Status: 422, Message: "Tanggal pengiriman aktual tidak boleh mendahului tanggal order."}
		}

		// Every live line must already be a real, scheduled work unit; no line is invented or skipped.
		var unscheduled, notProcessed int
		if err := tx.QueryRowContext(ctx, `SELECT
			COALESCE(SUM(shipment_id IS NULL),0),
			COALESCE(SUM(status NOT IN ('diproses','dikirim','terkirim')),0)
			FROM order_items WHERE order_id = ? AND status <> 'dibatalkan' FOR UPDATE`, in.OrderID).
			Scan(&unscheduled, &notProcessed); err != nil {
			return err
		}
		if unscheduled > 0 {
			return &DomainError{Status: 422, Message: "Ada item yang belum dijadwalkan ke pengiriman; jadwalkan terlebih dahulu."}
		}
		if notProcessed > 0 {
			return &DomainError{Status: 422, Message: "Ada item yang belum diproses; selesaikan penerimaan/pemrosesan item terlebih dahulu."}
		}

		rows, err := tx.QueryContext(ctx, `SELECT DISTINCT sh.id, sh.status, sh.delivery_mode, sh.courier_id,
			COALESCE(sh.shipping_provider_code,'')
			FROM shipments sh JOIN order_items i ON i.shipment_id = sh.id
			WHERE i.order_id = ? AND i.status <> 'dibatalkan' ORDER BY sh.id`, in.OrderID)
		if err != nil {
			return err
		}
		type shipment struct {
			id       int64
			status   string
			mode     string
			courier  sql.NullInt64
			provider string
		}
		var shipments []shipment
		for rows.Next() {
			var sh shipment
			if err := rows.Scan(&sh.id, &sh.status, &sh.mode, &sh.courier, &sh.provider); err != nil {
				rows.Close()
				return err
			}
			shipments = append(shipments, sh)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}

		for _, sh := range shipments {
			if sh.status == "delivered" {
				continue
			}
			standardKurirToko := sh.mode == "standard" && sh.provider != "expedition" && sh.provider != "pickup"
			if standardKurirToko && sh.status == "pending" {
				// The Admin names who delivered. A shipment that already carries a courier keeps it unless the
				// Admin picked another; a shipment with none REQUIRES one — never guessed.
				if in.CourierID == 0 && in.ExecutorUserID == 0 {
					if !sh.courier.Valid {
						return &DomainError{Status: 422, Message: "Pilih kurir yang mengirim pesanan ini."}
					}
				} else if _, err := s.assignCourierInTx(ctx, tx, a, sh.id, in.CourierID, in.ExecutorUserID); err != nil {
					return err
				}
			}
			var openItems int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM order_items WHERE shipment_id = ? AND status = 'diproses'`,
				sh.id).Scan(&openItems); err != nil {
				return err
			}
			if openItems > 0 {
				if err := s.transition(ctx, tx, a, sh.id, 0, "dikirim", nil); err != nil {
					return err
				}
			}
			if err := s.transition(ctx, tx, a, sh.id, 0, "terkirim", nil); err != nil {
				return err
			}
		}

		var undelivered int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM order_items WHERE order_id = ? AND status NOT IN ('dibatalkan','terkirim')`,
			in.OrderID).Scan(&undelivered); err != nil {
			return err
		}
		if undelivered > 0 {
			return &DomainError{Status: 422, Message: "Tidak semua item dapat diselesaikan; pengiriman tidak dicatat terkirim sebagian."}
		}

		// The Owner records a DATE, not a time: store the Jakarta calendar day's start, never an invented hour.
		stamp := day.UTC().Format("2006-01-02 15:04:05")
		if _, err := tx.ExecContext(ctx, `UPDATE shipments SET delivered_at = ?,
			shipped_at = IF(shipped_at IS NULL OR shipped_at > ?, ?, shipped_at), updated_at = UTC_TIMESTAMP(6)
			WHERE status = 'delivered' AND id IN (SELECT shipment_id FROM (
				SELECT DISTINCT shipment_id FROM order_items WHERE order_id = ? AND shipment_id IS NOT NULL) x)`,
			stamp, stamp, stamp, in.OrderID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE order_items SET handed_over_at = ?, updated_at = UTC_TIMESTAMP(6)
			WHERE order_id = ? AND handed_over_at IS NOT NULL AND handed_over_at > ?`, stamp, in.OrderID, stamp); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE orders SET delivery_date_actual = ?, updated_at = UTC_TIMESTAMP(6)
			WHERE id = ? AND status = 'terkirim'`, stamp, in.OrderID); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO activity_logs (causer_id, subject_type, subject_id, event,
			description, properties, created_at)
			VALUES (?, 'App\\Models\\Order', ?, 'order.admin_marked_delivered', NULL, ?, UTC_TIMESTAMP(6))`,
			a.ID, in.OrderID, mustJSON(map[string]any{
				"delivered_on": in.DeliveredOn, "courier_id": in.CourierID, "executor_user_id": in.ExecutorUserID,
				"recorded_by": a.ID, "actor_role": a.Role,
			}))
		return err
	})
	if err != nil {
		return 0, err
	}
	return in.OrderID, nil
}
