package api

import (
	"context"
	"database/sql"
	"net/http"
	"strings"

	"github.com/kmsitcomputer/primeclassy-go/internal/auth"
	"github.com/kmsitcomputer/primeclassy-go/internal/httpx"
)

// selfOrderAllowed applies the live Admin setting only to a consumer ordering for their own account.
// Staff-assisted orders deliberately bypass this switch and retain their existing network permissions.
func selfOrderAllowed(ctx context.Context, s *Server, consumer *auth.User) (bool, error) {
	var salesID, korsalID sql.NullInt64
	if err := s.database.QueryRowContext(ctx, `SELECT sales_id, korsal_id FROM users WHERE id=? AND deleted_at IS NULL`, consumer.ID).Scan(&salesID, &korsalID); err != nil {
		return false, err
	}
	owners := []sql.NullInt64{salesID, korsalID}
	for index, ownerID := range owners {
		if !ownerID.Valid {
			continue
		}
		var ownerRole string
		if err := s.database.QueryRowContext(ctx, `SELECT r.slug FROM users u JOIN roles r ON r.id=u.role_id JOIN users c ON c.id=? AND c.deleted_at IS NULL WHERE u.id=? AND u.deleted_at IS NULL AND u.agent_id <=> c.agent_id`, consumer.ID, ownerID.Int64).Scan(&ownerRole); err != nil {
			if err == sql.ErrNoRows {
				return false, nil
			}
			return false, err
		}
		key := selfOrderSettingKey(index, ownerRole)
		if key == "" {
			continue
		}
		var value sql.NullString
		err := s.database.QueryRowContext(ctx, "SELECT value FROM settings WHERE `key`=? AND `group`='checkout'", key).Scan(&value)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return false, err
		}
		if value.String == "0" || value.String == "false" {
			return false, nil
		}
	}
	return true, nil // unassigned consumers retain the existing self-order behavior
}

const (
	selfOrderSales  = "checkout_self_order_sales"
	selfOrderKorsal = "checkout_self_order_korsal"
	selfOrderSKS    = "checkout_self_order_sks"
	selfOrderKKS    = "checkout_self_order_kks"
)

func selfOrderSettingKey(ownerIndex int, role string) string {
	if ownerIndex == 0 {
		switch role {
		case auth.RoleSales:
			return selfOrderSales
		case auth.RoleSalesKurirSub:
			return selfOrderSKS
		}
	} else {
		switch role {
		case auth.RoleKorsal:
			return selfOrderKorsal
		case auth.RoleKorsalKurirSub:
			return selfOrderKKS
		}
	}
	return ""
}

func (s *Server) handleCheckoutSettingsGet(w http.ResponseWriter, r *http.Request) {
	values := map[string]bool{}
	for _, key := range []string{selfOrderSales, selfOrderKorsal, selfOrderSKS, selfOrderKKS} {
		var value string
		err := s.database.QueryRowContext(r.Context(), "SELECT value FROM settings WHERE `key`=? AND `group`='checkout'", key).Scan(&value)
		if err != nil && err != sql.ErrNoRows {
			writeError(w, r, err)
			return
		}
		values[key] = err == sql.ErrNoRows || (value != "0" && value != "false")
	}
	httpx.OK(w, values, "OK", nil)
}

func (s *Server) handleCheckoutSettingsPut(w http.ResponseWriter, r *http.Request) {
	var body map[string]*bool
	if err := httpx.DecodeJSON(r, &body); err != nil {
		writeError(w, r, err)
		return
	}
	keys := []string{selfOrderSales, selfOrderKorsal, selfOrderSKS, selfOrderKKS}
	for _, key := range keys {
		if body[key] == nil {
			writeError(w, r, httpx.Validation(map[string][]string{key: {"This field is required."}}))
			return
		}
	}
	err := s.database.Tx(r.Context(), func(ctx context.Context, tx *sql.Tx) error {
		for _, key := range keys {
			value := "0"
			if *body[key] {
				value = "1"
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO settings (`key`,value,`group`,is_public,created_at,updated_at) VALUES (?,?, 'checkout',0,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6)) ON DUPLICATE KEY UPDATE value=VALUES(value),`group`='checkout',is_public=0,updated_at=UTC_TIMESTAMP(6)", key, value); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	s.handleCheckoutSettingsGet(w, r)
}

func denySelfOrderIfDisabled(w http.ResponseWriter, r *http.Request, s *Server, actor, target *auth.User) bool {
	if actor == nil || target == nil || actor.ID != target.ID || !actor.IsRole(auth.RoleKonsumen) {
		return false
	}
	allowed, err := selfOrderAllowed(r.Context(), s, actor)
	if err != nil {
		writeError(w, r, err)
		return true
	}
	if !allowed {
		writeError(w, r, &httpx.Error{Status: http.StatusForbidden, Message: "Pemesanan mandiri konsumen sedang dinonaktifkan."})
		return true
	}
	return false
}

func selfOrderIdempotencyReplay(ctx context.Context, s *Server, actor, target *auth.User, key string) (bool, error) {
	if actor == nil || target == nil || actor.ID != target.ID || !actor.IsRole(auth.RoleKonsumen) || strings.TrimSpace(key) == "" {
		return false, nil
	}
	var exists bool
	err := s.database.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM orders WHERE idempotency_key=? AND placed_by_user_id=? AND konsumen_id=?)`, key, actor.ID, target.ID).Scan(&exists)
	return exists, err
}
