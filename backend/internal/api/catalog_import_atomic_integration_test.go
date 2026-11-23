package api

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/kmsitcomputer/primeclassy-go/internal/auth"
	"github.com/kmsitcomputer/primeclassy-go/internal/catalog"
	"github.com/kmsitcomputer/primeclassy-go/internal/config"
	"github.com/kmsitcomputer/primeclassy-go/internal/db"
	"github.com/xuri/excelize/v2"
)

func TestCatalogImportReadsExportWorkbook(t *testing.T) {
	file := excelize.NewFile()
	defer file.Close()
	sheet := file.GetSheetName(0)
	if err := file.SetSheetRow(sheet, "A1", &catalog.ExportHeaders); err != nil {
		t.Fatal(err)
	}
	values := []any{"simple", "QA-ROUNDTRIP", "qa-roundtrip", "QA product", "", "draft", 1000, 100}
	if err := file.SetSheetRow(sheet, "A2", &values); err != nil {
		t.Fatal(err)
	}
	raw, err := file.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	rows, err := importSheet(raw.Bytes())
	if err != nil || len(rows) != 1 || rows[0]["sku"] != "QA-ROUNDTRIP" || rows[0]["price"] != "1000" {
		t.Fatalf("export workbook did not round trip: %v", err)
	}
	if err := file.SetCellFormula(sheet, "G2", "=1+1"); err != nil {
		t.Fatal(err)
	}
	raw, err = file.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := importSheet(raw.Bytes()); err == nil || !strings.Contains(err.Error(), "rumus") {
		t.Fatal("formula cells must still be rejected")
	}
}

func TestCatalogImportStockRollbackAndReplay(t *testing.T) {
	path := os.Getenv("GO_ENV_FILE")
	if path == "" {
		t.Skip("requires isolated testing database")
	}
	cfg, err := config.Load(config.FileGetter(path))
	if err != nil || cfg.Env != config.EnvTesting || cfg.DB.Database != "primeclassy_testing" {
		t.Fatal("requires the primeclassy_testing database")
	}
	ctx := context.Background()
	database, err := db.Open(ctx, cfg.DB)
	if err != nil {
		t.Fatal("cannot open testing database")
	}
	defer database.Close()
	lock, err := database.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	var acquired int
	if err := lock.QueryRowContext(ctx, "SELECT GET_LOCK('primeclassy:testrun:primeclassy_testing',0)").Scan(&acquired); err != nil || acquired != 1 {
		t.Fatal("testing database already in use")
	}
	defer lock.ExecContext(ctx, "DO RELEASE_LOCK('primeclassy:testrun:primeclassy_testing')")

	var actor auth.User
	var agentID int64
	if err := database.QueryRowContext(ctx, `SELECT u.id,u.agent_id FROM users u JOIN roles r ON r.id=u.role_id
		WHERE r.slug='admin' AND u.status='active' AND u.deleted_at IS NULL AND u.agent_id IS NOT NULL ORDER BY u.id LIMIT 1`).
		Scan(&actor.ID, &agentID); err != nil {
		t.Fatal(err)
	}
	actor.Role, actor.AgentID = "admin", &agentID
	token := strings.ToLower(rand.Text())
	sku := "IMP011-IMPORT-" + token
	slug := "imp011-import-" + token
	qty := int64(2)
	plan := &importPlan{Type: "simple", Action: "create", Sku: sku, StockTarget: &qty,
		Changes: map[string]any{"name": "IMP011 Import Regression", "slug": slug, "price": 1000, "weight_grams": 100, "status": "active"},
		Row:     map[string]string{"sku": sku, "stock_target": "2"}}
	s := &Server{database: database}
	defer func() {
		var productID, opnameID int64
		if err := database.QueryRowContext(ctx, "SELECT id FROM products WHERE sku=? AND slug=?", sku, slug).Scan(&productID); errors.Is(err, sql.ErrNoRows) {
			return
		} else if err != nil {
			t.Error(err)
			return
		}
		err := database.QueryRowContext(ctx, "SELECT stock_opname_id FROM stock_opname_items WHERE product_id=?", productID).Scan(&opnameID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			t.Error(err)
		}
		cleanup := []struct {
			query string
			args  []any
		}{
			{"DELETE FROM stock_opname_items WHERE product_id=? AND stock_opname_id=?", []any{productID, opnameID}},
			{"DELETE FROM stock_opnames WHERE id=? AND status='draft'", []any{opnameID}},
			{"DELETE FROM warehouse_stock_revisions WHERE target_key=? AND revision=0", []any{fmt.Sprintf("%d:transit:0:p:%d", agentID, productID)}},
			{"DELETE FROM catalog_skus WHERE sku=? AND owner_type='product' AND owner_id=?", []any{sku, productID}},
			{"DELETE FROM products WHERE id=? AND sku=?", []any{productID, sku}},
		}
		for _, op := range cleanup {
			if _, err := database.ExecContext(ctx, op.query, op.args...); err != nil {
				t.Error(err)
			}
		}
	}()

	missingLocation := int64(-1)
	invalid := &importContext{AgentID: agentID, StockType: "sub", SubLocationID: &missingLocation}
	if _, err := s.importApplyRow(ctx, &actor, plan, invalid, token); err == nil {
		t.Fatal("staging with an invalid Sub Location must fail")
	}
	var products, skus int
	if err := database.QueryRowContext(ctx, "SELECT (SELECT COUNT(*) FROM products WHERE sku=?),(SELECT COUNT(*) FROM catalog_skus WHERE sku=?)", sku, sku).Scan(&products, &skus); err != nil || products != 0 || skus != 0 {
		t.Fatal("a failed stage left a product or SKU")
	}
	target := &importContext{AgentID: agentID, StockType: "transit"}
	if outcome, err := s.importApplyRow(ctx, &actor, plan, target, token); err != nil || outcome != "catalog_withheld_stock_pending" {
		t.Fatalf("stage outcome=%q error=%v", outcome, err)
	}
	if outcome, err := s.importApplyRow(ctx, &actor, plan, target, token); err != nil || outcome != "stock_pending_replay" {
		t.Fatalf("replay outcome=%q error=%v", outcome, err)
	}
	plan.Row["stock_target"] = "3"
	if _, err := s.importApplyRow(ctx, &actor, plan, target, token); !errors.Is(err, errImportConflict) {
		t.Fatal("modified replay did not return an idempotency conflict")
	}
	var status string
	var systemQty, targetQty, count, stockRows int
	if err := database.QueryRowContext(ctx, `SELECT p.status,i.system_quantity,i.import_target_quantity,
		(SELECT COUNT(*) FROM stock_opname_items WHERE product_id=p.id),
		(SELECT COUNT(*) FROM warehouse_stocks WHERE product_id=p.id)
		FROM products p JOIN stock_opname_items i ON i.product_id=p.id WHERE p.sku=?`, sku).
		Scan(&status, &systemQty, &targetQty, &count, &stockRows); err != nil || status != "draft" || systemQty != 0 || targetQty != 2 || count != 1 || stockRows != 0 {
		t.Fatal("staging or replay changed stock or created a duplicate draft")
	}
	if _, err := database.ExecContext(ctx, "UPDATE products SET weight_grams=NULL WHERE sku=? AND slug=?", sku, slug); err != nil {
		t.Fatal(err)
	}
	rows, err := catalog.ExportRows(ctx, database, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row[1] == sku {
			if row[7] != nil {
				t.Fatal("an absent weight must be exported as a blank cell")
			}
			return
		}
	}
	t.Fatal("synthetic product missing from catalog export")
}
