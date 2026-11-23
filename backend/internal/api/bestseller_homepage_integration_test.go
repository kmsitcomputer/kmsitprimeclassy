package api

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/kmsitcomputer/primeclassy-go/internal/config"
	"github.com/kmsitcomputer/primeclassy-go/internal/db"
	"github.com/kmsitcomputer/primeclassy-go/internal/dispatch"
)

func TestBestsellerHomepageUsesScopedReceipts(t *testing.T) {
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
		t.Fatal("cannot obtain testing connection")
	}
	defer lock.Close()
	var acquired int
	if err := lock.QueryRowContext(ctx, "SELECT GET_LOCK('primeclassy:testrun:primeclassy_testing',0)").Scan(&acquired); err != nil || acquired != 1 {
		t.Fatal("testing database already in use")
	}
	defer lock.ExecContext(ctx, "DO RELEASE_LOCK('primeclassy:testrun:primeclassy_testing')")

	var item, productID, superID int64
	var referral string
	err = database.QueryRowContext(ctx, `SELECT i.id,i.product_id,u.referral_code FROM order_items i
		JOIN orders o ON o.id=i.order_id JOIN users u ON u.id=o.agent_id JOIN roles r ON r.id=u.role_id
		JOIN products p ON p.id=i.product_id
		WHERE r.slug='agen' AND u.status='active' AND u.deleted_at IS NULL AND u.referral_code IS NOT NULL
		AND o.status<>'dibatalkan' AND o.payment_status='paid' AND o.remaining_amount<=0
		AND i.status='terkirim' AND i.fulfilled_quantity>0 AND i.returned_quantity=0
		AND p.status='active' AND p.deleted_at IS NULL AND i.created_at<=UTC_TIMESTAMP()
		AND NOT EXISTS(SELECT 1 FROM order_item_receipts ir WHERE ir.order_item_id=i.id)
		AND NOT EXISTS(SELECT 1 FROM return_items ri WHERE ri.order_item_id=i.id)
		ORDER BY i.id LIMIT 1`).Scan(&item, &productID, &referral)
	if errors.Is(err, sql.ErrNoRows) {
		t.Skip("requires a delivered paid fixture with no receipt or return")
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := database.QueryRowContext(ctx, `SELECT u.id FROM users u JOIN roles r ON r.id=u.role_id
		WHERE r.slug='super_admin' AND u.deleted_at IS NULL LIMIT 1`).Scan(&superID); err != nil {
		t.Fatal(err)
	}

	receipts := dispatch.New(database)
	actor := dispatch.Actor{ID: superID, Role: "super_admin", IsSuper: true}
	date, key := time.Now().UTC().Format("2006-01-02"), "IMP011-RANK-TEST-"+rand.Text()
	addReceipt := func() map[string]any {
		t.Helper()
		result, err := receipts.RecordItemReceipt(ctx, actor, item, 1, date, sql.NullString{}, sql.NullInt64{}, sql.NullString{}, key)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	first := addReceipt()
	defer func() {
		if _, err := database.ExecContext(ctx, `DELETE FROM activity_logs WHERE event='order_item.receipt_recorded' AND
			causer_id=? AND JSON_EXTRACT(properties,'$.receipt_id')=?`, superID, first["id"]); err != nil {
			t.Error(err)
		}
		if _, err := database.ExecContext(ctx, "DELETE FROM order_item_receipts WHERE id=? AND idempotency_key=?", first["id"], key); err != nil {
			t.Error(err)
		}
	}()
	replay := addReceipt()
	list, err := receipts.ItemReceipts(ctx, actor, item)
	if err != nil {
		t.Fatal(err)
	}
	records := list.([]map[string]any)
	if first["id"] != replay["id"] || first["received_on"] != date || replay["received_on"] != date || len(records) != 1 || records[0]["received_on"] != date {
		t.Fatal("receipt date or idempotency changed across create, replay and list")
	}

	result, err := database.ExecContext(ctx, `INSERT INTO cms_homepage_blocks(type,content,is_active,sort_order)
		VALUES ('bestseller','{"heading":"IMP011 Bestseller Regression","period":"all","limit":12}',1,9999)`)
	if err != nil {
		t.Fatal(err)
	}
	blockID, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := database.ExecContext(ctx, "DELETE FROM cms_homepage_blocks WHERE id=?", blockID); err != nil {
			t.Error(err)
		}
	}()
	type card struct {
		ID int64 `json:"id"`
	}
	type feed struct {
		Data []struct {
			ID      int64 `json:"id"`
			Content struct {
				Products []card `json:"products"`
			} `json:"content"`
		} `json:"data"`
	}
	s := &Server{database: database}
	get := func(handler http.HandlerFunc, uri string, result any) {
		t.Helper()
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, uri, nil))
		if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), result) != nil {
			t.Fatalf("%s returned unexpected status or body: %d", uri, res.Code)
		}
	}
	blockProducts := func(uri string) []int64 {
		t.Helper()
		var response feed
		get(s.handleHomepage, uri, &response)
		for _, block := range response.Data {
			if block.ID == blockID && block.Content.Products != nil {
				ids := make([]int64, 0, len(block.Content.Products))
				for _, card := range block.Content.Products {
					ids = append(ids, card.ID)
				}
				return ids
			}
		}
		t.Fatal("bestseller block missing from homepage feed")
		return nil
	}
	ref := url.QueryEscape(referral)
	var ranked struct{ Data []card }
	get(s.handleBestsellers, "/api/v1/bestsellers?period=all&limit=12&ref="+ref, &ranked)
	var ids []int64
	for _, card := range ranked.Data {
		ids = append(ids, card.ID)
	}
	if !slices.Contains(ids, productID) || !slices.Equal(blockProducts("/api/v1/homepage?ref="+ref), ids) {
		t.Fatal("homepage and standalone ranking do not match the receipt fixture")
	}
	if len(blockProducts("/api/v1/homepage?agent_id=10")) != 0 {
		t.Fatal("anonymous request without a referral resolved a ranking")
	}
}
