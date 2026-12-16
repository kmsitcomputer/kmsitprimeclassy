package orders

import (
	"context"
	"database/sql"
	"errors"
)

// CreateImported authorizes the narrowly scoped Import Transaksi capability, then
// delegates the write to Create so pricing, stock locking/reservation, invoice,
// payment initialization, commissions and audit remain on the canonical path.
// It does not grant these roles ordinary checkout or CRM permissions.
func (s *Service) CreateImported(ctx context.Context, in Input, role string, actorAgentID *int64, branchID int64, buyerID, crmCustomerID int64) (*Order, bool, error) {
	if s == nil || s.Database == nil || in.ActorID <= 0 || branchID <= 0 || (buyerID <= 0) == (crmCustomerID <= 0) {
		return nil, false, ErrOrderNotFound
	}
	var currentRole, status string
	var currentAgent sql.NullInt64
	err := s.Database.QueryRowContext(ctx, `SELECT r.slug,u.status,u.agent_id FROM users u JOIN roles r ON r.id=u.role_id
		WHERE u.id=? AND u.deleted_at IS NULL`, in.ActorID).Scan(&currentRole, &status, &currentAgent)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, ErrOrderNotFound
	}
	if err != nil {
		return nil, false, err
	}
	if status != "active" || currentRole != role {
		return nil, false, ErrOrderNotFound
	}
	if currentAgent.Valid != (actorAgentID != nil) || currentAgent.Valid && currentAgent.Int64 != *actorAgentID {
		return nil, false, ErrOrderNotFound
	}
	switch role {
	case "super_admin":
	case "agen", "admin":
		if !currentAgent.Valid || currentAgent.Int64 != branchID {
			return nil, false, ErrOrderNotFound
		}
	default:
		return nil, false, ErrOrderNotFound
	}

	if buyerID > 0 {
		var buyerAgent sql.NullInt64
		err = s.Database.QueryRowContext(ctx, `SELECT u.agent_id FROM users u JOIN roles r ON r.id=u.role_id
			WHERE u.id=? AND u.deleted_at IS NULL AND u.status='active' AND r.slug='konsumen'`, buyerID).Scan(&buyerAgent)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, ErrOrderNotFound
		}
		if err != nil {
			return nil, false, err
		}
		if !buyerAgent.Valid || buyerAgent.Int64 != branchID {
			return nil, false, ErrOrderNotFound
		}
		in.KonsumenID = buyerID
		in.CRM = nil
	} else {
		var origin CrmOrigin
		var phone sql.NullString
		var archived sql.NullTime
		var ownerRole string
		var ownerAgent sql.NullInt64
		err = s.Database.QueryRowContext(ctx, `SELECT c.agent_id,c.owner_user_id,c.name,c.phone,c.archived_at,
			u.korsal_id,r.slug,u.agent_id FROM crm_customers c
			JOIN users u ON u.id=c.owner_user_id JOIN roles r ON r.id=u.role_id WHERE c.id=?`, crmCustomerID).
			Scan(&origin.AgentID, &origin.OwnerID, &origin.BuyerName, &phone, &archived, &origin.OwnerKorsalID, &ownerRole, &ownerAgent)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, ErrOrderNotFound
		}
		if err != nil {
			return nil, false, err
		}
		if archived.Valid || origin.AgentID != branchID || !ownerAgent.Valid || ownerAgent.Int64 != branchID ||
			(ownerRole != "sales" && ownerRole != "sales-kurir-sub" && ownerRole != "korsal" && ownerRole != "korsal-kurir-sub") {
			return nil, false, ErrOrderNotFound
		}
		if phone.Valid {
			origin.BuyerPhone = &phone.String
		}
		origin.CustomerID = crmCustomerID
		in.CRM = &origin
		in.KonsumenID = 0
	}
	// Import source cannot choose a stock location or Sub entitlement. The
	// canonical resolver chooses the Agent stock path, preserving existing stock
	// locking and Sub-stock authorization boundaries.
	in.StockSource = nil
	in.SubLocationID = nil
	return s.Create(ctx, in)
}
