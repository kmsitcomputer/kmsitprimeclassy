package api

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-sql-driver/mysql"
	"github.com/kmsitcomputer/primeclassy-go/internal/db"
	"testing"

	"github.com/kmsitcomputer/primeclassy-go/internal/auth"
	"github.com/kmsitcomputer/primeclassy-go/internal/checkout"
	"github.com/kmsitcomputer/primeclassy-go/internal/config"
	"github.com/kmsitcomputer/primeclassy-go/internal/transactionimport"
)

func TestImportOperationVersionsDecodePreviewContract(t *testing.T) {
	const payload = `{"source_version":"aabbcc","mapping_version":2,"validation_version":1,"resolution_version":4,"preview_version":1}`
	var versions importOperationVersions
	if err := json.Unmarshal([]byte(payload), &versions); err != nil {
		t.Fatalf("decode operation versions: %v", err)
	}
	if versions.SourceVersion != "aabbcc" || versions.MappingVersion != 2 || versions.ValidationVersion != 1 || versions.ResolutionVersion != 4 || versions.PreviewVersion != 1 {
		t.Fatalf("decoded versions do not match preview contract: %+v", versions)
	}
}

func TestTransactionImportExampleDownloadUsesAgentAndExistingBranchScope(t *testing.T) {
	branch := int64(266)
	otherBranch := int64(267)
	cases := []struct {
		name  string
		actor *auth.User
		want  bool
	}{
		{"super admin", &auth.User{ID: 1, Role: "super_admin", Status: "active"}, true},
		{"owner agent", &auth.User{ID: 266, Role: "agen", Status: "active", AgentID: &branch}, true},
		{"other agent", &auth.User{ID: 267, Role: "agen", Status: "active", AgentID: &otherBranch}, false},
		{"agent with forged branch", &auth.User{ID: 267, Role: "agen", Status: "active", AgentID: &branch}, false},
		{"assigned admin", &auth.User{ID: 12, Role: "admin", Status: "active", AgentID: &branch}, true},
		{"other branch admin", &auth.User{ID: 13, Role: "admin", Status: "active", AgentID: &otherBranch}, false},
		{"finance", &auth.User{ID: 14, Role: "keuangan", Status: "active", AgentID: &branch}, false},
		{"inactive owner", &auth.User{ID: 266, Role: "agen", Status: "suspended", AgentID: &branch}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := canDownloadTransactionImportExample(tc.actor, 266); got != tc.want {
				t.Fatalf("canDownloadTransactionImportExample()=%v, want %v", got, tc.want)
			}
		})
	}
}

func TestTransactionImportExampleStorageRequiresPrivateRegularFile(t *testing.T) {
	root := t.TempDir()
	server := &Server{cfg: config.Config{StorageRoot: root, TransactionImportExampleAgentID: 266}}
	path := server.transactionImportExamplePath()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("private workbook"), 0600); err != nil {
		t.Fatal(err)
	}
	if !server.transactionImportExampleExists() {
		t.Fatal("private workbook should be available")
	}
	data, err := server.readTransactionImportExample()
	if err != nil || string(data) != "private workbook" {
		t.Fatalf("read private workbook: %q, %v", data, err)
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if server.transactionImportExampleExists() {
		t.Fatal("workbook with group/world permissions must not be advertised")
	}
	if _, err := server.readTransactionImportExample(); err == nil {
		t.Fatal("workbook with group/world permissions must not be served")
	}
}

func TestTransactionImportExampleHandlerDoesNotExposeWorkbookAcrossAgentScope(t *testing.T) {
	root := t.TempDir()
	server := &Server{cfg: config.Config{StorageRoot: root, TransactionImportExampleAgentID: 266}}
	path := server.transactionImportExamplePath()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	const workbook = "approved-private-example"
	if err := os.WriteFile(path, []byte(workbook), 0600); err != nil {
		t.Fatal(err)
	}
	request := func(actor *auth.User) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/agent/transaction-imports/templates/example", nil)
		r.SetPathValue("template", "example")
		r = r.WithContext(withState(r.Context(), &requestState{User: actor, Locale: "id"}))
		w := httptest.NewRecorder()
		server.handleTransactionImportTemplateDownload(w, r)
		return w
	}
	branchOwner := int64(266)
	otherBranch := int64(267)
	allowed := request(&auth.User{ID: 266, Role: "agen", AgentID: &branchOwner, Status: "active"})
	if allowed.Code != http.StatusOK || allowed.Body.String() != workbook || allowed.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("owner download status=%d cache=%q body=%q", allowed.Code, allowed.Header().Get("Cache-Control"), allowed.Body.String())
	}
	denied := request(&auth.User{ID: 267, Role: "agen", AgentID: &otherBranch, Status: "active"})
	if denied.Code != http.StatusNotFound || strings.Contains(denied.Body.String(), workbook) {
		t.Fatalf("foreign Agent download status=%d body=%q", denied.Code, denied.Body.String())
	}
	unauthenticated := request(nil)
	if unauthenticated.Code != http.StatusNotFound || strings.Contains(unauthenticated.Body.String(), workbook) {
		t.Fatalf("unauthenticated direct handler status=%d body=%q", unauthenticated.Code, unauthenticated.Body.String())
	}
}

func TestImportPaymentPreviewKeepsSourceDeclarationUnverified(t *testing.T) {
	order := transactionimport.NormalizedOrder{Payments: []map[string]transactionimport.FieldValue{{
		"source_payment_ref":  {Normalized: "PAY-01"},
		"event_type":          {Normalized: "installment"},
		"payment_method":      {Normalized: "transfer"},
		"amount":              {Normalized: "125000.00"},
		"declared_event_date": {Normalized: "2026-11-25"},
		"evidence_ref":        {Normalized: "proof-01"},
		"source_event_status": {Normalized: "paid"},
	}}}
	declarations := importPaymentPreviewDeclarations(order)
	if len(declarations) != 1 {
		t.Fatalf("got %d declarations, want 1", len(declarations))
	}
	if declarations[0]["source_event_status"] != "paid" || declarations[0]["amount"] != "125000.00" {
		t.Fatalf("source declaration was not preserved: %#v", declarations[0])
	}
	if _, verified := declarations[0]["verified"]; verified {
		t.Fatal("source status must not be represented as canonical payment verification")
	}
}

func TestImportEvidenceHandoffRequiresExactSingleCanonicalPaymentEvent(t *testing.T) {
	declaration := map[string]transactionimport.FieldValue{
		"source_payment_ref": {Normalized: "PAY-01"},
		"event_type":         {Normalized: "down_payment"},
		"payment_method":     {Normalized: "transfer"},
	}
	order := transactionimport.NormalizedOrder{Payments: []map[string]transactionimport.FieldValue{declaration}}
	if !validImportEvidenceHandoff(order, "PAY-01", false, "TRANSFER") {
		t.Fatal("expected the matching canonical transfer declaration to be accepted")
	}
	if validImportEvidenceHandoff(order, "PAY-02", false, "transfer") || validImportEvidenceHandoff(order, "PAY-01", true, "transfer") {
		t.Fatal("mismatched reference or COD mode must be rejected")
	}
	order.Payments = append(order.Payments, declaration)
	if validImportEvidenceHandoff(order, "PAY-01", false, "transfer") {
		t.Fatal("multiple source payment events must not be ambiguously linked")
	}
}

func TestImportEvidenceHandoffAcceptsCanonicalDownPaymentLabel(t *testing.T) {
	order := transactionimport.NormalizedOrder{Payments: []map[string]transactionimport.FieldValue{{
		"source_payment_ref": {Normalized: "DP-01"},
		"event_type":         {Normalized: "down_payment"},
		"payment_method":     {Normalized: "Uang Muka (DP)"},
	}}}
	if !validImportEvidenceHandoff(order, "DP-01", false, "down_payment") {
		t.Fatal("approved down-payment method label must resolve to the canonical down_payment code")
	}
}

func TestImportQuoteCarriesVoucherIntoCanonicalPricing(t *testing.T) {
	order := transactionimport.NormalizedOrder{
		Fields:  map[string]transactionimport.FieldValue{"voucher_code": {Normalized: "PROMO-10"}},
		Details: []map[string]transactionimport.FieldValue{{"quantity": {Normalized: "1"}}},
	}
	request := importQuoteRequest(order, transactionimport.CanonicalValidationResult{Lines: []transactionimport.CanonicalCatalogLine{{ProductID: 4, Active: true}}})
	if request.VoucherCode == nil || *request.VoucherCode != "PROMO-10" {
		t.Fatalf("canonical quote omitted voucher intent: %#v", request.VoucherCode)
	}
}

func TestImportQuoteUsesCanonicalCRMOwnerForBranchResolution(t *testing.T) {
	if got := importQuoteActorID(transactionimport.CanonicalBuyer{ID: 25, Role: "crm", OwnerUserID: 900021}); got != 900021 {
		t.Fatalf("CRM quote actor=%d; want canonical owner 900021", got)
	}
	if got := importQuoteActorID(transactionimport.CanonicalBuyer{ID: 900010, Role: "konsumen"}); got != 900010 {
		t.Fatalf("consumer quote actor=%d; want buyer ID", got)
	}
}

func TestImportQuotePreservesOnlyApprovedSmartResolutionFields(t *testing.T) {
	got := importQuoteResolutionIssues(&checkout.Problem{Status: http.StatusUnprocessableEntity, Fields: map[string]string{
		"voucher_code": "Voucher tidak berlaku.",
		"province_id":  "Provinsi tidak valid.",
		"district_id":  "Kecamatan tidak valid.",
		"quantity":     "Jumlah tidak valid.",
	}})
	if len(got) != 3 {
		t.Fatalf("got issues=%+v; want only three approved resolution fields", got)
	}
	fields := map[string]bool{}
	for _, issue := range got {
		fields[issue.Field] = true
	}
	if !fields["voucher_code"] || !fields["province_id"] || !fields["district_id"] || fields["quantity"] {
		t.Fatalf("quote field allowlist mismatch: %+v", fields)
	}
	classification, issues := classifyImportQuoteFailure(&checkout.Problem{Status: http.StatusUnprocessableEntity, Fields: map[string]string{"voucher_code": "Voucher tidak berlaku."}})
	if classification != "blocked" || len(issues) != 1 {
		t.Fatalf("resolvable quote failure classification=%q issues=%+v", classification, issues)
	}
	classification, issues = classifyImportQuoteFailure(&checkout.Problem{Status: http.StatusUnprocessableEntity, Message: "Shipping quote failed"})
	if classification != "warning" || len(issues) != 0 {
		t.Fatalf("non-resolvable quote failure classification=%q issues=%+v", classification, issues)
	}
	if got := importQuoteResolutionIssues(errors.New("network timeout")); got != nil {
		t.Fatalf("generic quote error must remain non-resolvable: %+v", got)
	}
}

func TestImportBuyerAddressIssueRejectsCRMAddressBookReference(t *testing.T) {
	order := transactionimport.NormalizedOrder{Fields: map[string]transactionimport.FieldValue{"address_id": {Normalized: "123"}}}
	if issue := importBuyerAddressIssue(transactionimport.CanonicalBuyer{Role: "crm"}, order); issue == nil || issue.Code != "crm_address_book_not_allowed" {
		t.Fatalf("CRM address book reference was not blocked: %+v", issue)
	}
	if issue := importBuyerAddressIssue(transactionimport.CanonicalBuyer{Role: "consumer"}, order); issue != nil {
		t.Fatalf("consumer saved address should remain eligible: %+v", issue)
	}
}

func TestImportReportCSVNeutralizesSpreadsheetFormulas(t *testing.T) {
	for _, value := range []string{"=1+1", "  +SUM(A1:A2)", "\t@cmd", "-42"} {
		if got := safeCSVCell(value); got != "'"+value {
			t.Errorf("safeCSVCell(%q)=%q", value, got)
		}
	}
	if got := safeCSVCell("ordinary-ref"); got != "ordinary-ref" {
		t.Fatalf("ordinary reference changed: %q", got)
	}
}

func TestTransactionImportActorsMatchOwnerDecision(t *testing.T) {
	if transactionImportActors != "super_admin,agen,admin" {
		t.Fatalf("transactionImportActors=%q", transactionImportActors)
	}
	for _, actor := range []*auth.User{
		{ID: 1, Role: "super_admin", Status: "active"},
		{ID: 2, Role: "agen", Status: "active", AgentID: testImportAgentID()},
		{ID: 3, Role: "admin", Status: "active", AgentID: testImportAgentID()},
	} {
		if _, _, ok := transactionImportScope(actor); !ok {
			t.Errorf("authorized role %q rejected", actor.Role)
		}
	}
	for _, role := range []string{"konsumen", "korsal", "sales", "sales-kurir-sub", "keuangan"} {
		if _, _, ok := transactionImportScope(&auth.User{ID: 9, Role: role, Status: "active", AgentID: testImportAgentID()}); ok {
			t.Errorf("role %q retained import scope", role)
		}
	}
}

func testImportAgentID() *int64 { value := int64(44); return &value }

func TestTransactionImportHTTPRoleAndBatchScope(t *testing.T) {
	dsn := os.Getenv("IMPORT_ISOLATED_TEST_DSN")
	if dsn == "" {
		t.Skip("requires dedicated transaction_import_testing database")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil || !strings.HasSuffix(cfg.DBName, "_testing") {
		t.Fatal("requires transaction_import_testing")
	}
	cfg.ParseTime = true
	conn, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	ctx := context.Background()
	database := &db.DB{DB: conn}
	repo := transactionimport.NewBatchRepository(database)
	var batch transactionimport.Batch
	branch := int64(10)
	err = database.Tx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		snapshot := make([]byte, 16)
		if _, err := rand.Read(snapshot); err != nil {
			return err
		}
		batch, err = repo.CreateBatch(ctx, tx, transactionimport.Batch{
			ScopeKind: "agent", ScopeID: uint64(branch), CreatedByUserID: 10,
			BusinessNamespaceID: "isolated-route-test", NamespaceConfigVersion: 1,
			SourceSnapshotID: snapshot, SnapshotChecksum: make([]byte, 32),
			RawDocumentFingerprint: make([]byte, 32), SnapshotStorageKey: "fixture",
			SourceMedia: "xlsx", State: transactionimport.BatchStatePreviewed,
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := conn.ExecContext(ctx, "DELETE FROM transaction_import_batches WHERE id=?", batch.ID); err != nil {
			t.Error(err)
		}
	})
	s := &Server{mux: http.NewServeMux(), database: database}
	s.registerTransactionImportRoutes()
	other := int64(20)
	for _, tc := range []struct {
		name   string
		actor  *auth.User
		status int
	}{
		{"anonymous", nil, http.StatusUnauthorized},
		{"super admin", &auth.User{ID: 1, Role: "super_admin", Status: "active"}, http.StatusOK},
		{"agent", &auth.User{ID: 10, Role: "agen", Status: "active", AgentID: &branch}, http.StatusOK},
		{"admin", &auth.User{ID: 11, Role: "admin", Status: "active", AgentID: &branch}, http.StatusOK},
		{"finance", &auth.User{ID: 12, Role: "keuangan", Status: "active", AgentID: &branch}, http.StatusForbidden},
		{"inactive", &auth.User{ID: 1, Role: "super_admin", Status: "inactive"}, http.StatusForbidden},
		{"other branch", &auth.User{ID: 20, Role: "agen", Status: "active", AgentID: &other}, http.StatusNotFound},
	} {
		for _, endpoint := range []struct {
			name string
			path string
		}{{"batch", fmt.Sprintf("/api/v1/agent/transaction-imports/batches/%d", batch.ID)}, {"report", fmt.Sprintf("/api/v1/agent/transaction-imports/batches/%d/report", batch.ID)}, {"history", "/api/v1/agent/transaction-imports/history"}} {
			want := tc.status
			if endpoint.name == "history" && tc.status == http.StatusNotFound {
				want = http.StatusOK
			}
			t.Run(tc.name+"/"+endpoint.name, func(t *testing.T) {
				r := httptest.NewRequest(http.MethodGet, endpoint.path, nil)
				r = r.WithContext(withState(r.Context(), &requestState{User: tc.actor, Locale: "id"}))
				w := httptest.NewRecorder()
				s.mux.ServeHTTP(w, r)
				if w.Code != want {
					t.Fatalf("HTTP status = %d, want %d: %s", w.Code, want, w.Body.String())
				}
			})
		}
	}
}

func TestImportNamespaceManagerEnforcesAgentBranchAtAPI(t *testing.T) {
	dsn := os.Getenv("IMPORT_ISOLATED_TEST_DSN")
	if dsn == "" {
		t.Skip("requires an isolated *_testing schema")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil || !strings.HasSuffix(cfg.DBName, "_testing") {
		t.Fatal("requires isolated *_testing schema")
	}
	cfg.ParseTime = true
	conn, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	database := &db.DB{DB: conn}
	ctx := context.Background()
	var agentRole int64
	if err := conn.QueryRowContext(ctx, "SELECT id FROM roles WHERE slug='agen'").Scan(&agentRole); err != nil {
		t.Fatal(err)
	}
	createAgent := func(name string) int64 {
		res, e := conn.ExecContext(ctx, "INSERT INTO users(role_id,name,email,status,password,created_at,updated_at) VALUES(?,?,?,'active','synthetic',UTC_TIMESTAMP(),UTC_TIMESTAMP())", agentRole, name, name+"@namespace-test.invalid")
		if e != nil {
			t.Fatal(e)
		}
		id, e := res.LastInsertId()
		if e != nil {
			t.Fatal(e)
		}
		if _, e = conn.ExecContext(ctx, "UPDATE users SET agent_id=id WHERE id=?", id); e != nil {
			t.Fatal(e)
		}
		return id
	}
	agentA := createAgent("Namespace Test Agent A")
	agentB := createAgent("Namespace Test Agent B")
	t.Cleanup(func() {
		_, _ = conn.ExecContext(ctx, "UPDATE users SET agent_id=NULL WHERE id IN (?,?)", agentA, agentB)
		_, _ = conn.ExecContext(ctx, "DELETE FROM users WHERE id IN (?,?)", agentA, agentB)
	})
	branchA, branchB := agentA, agentB
	agentAActor := &auth.User{ID: agentA, Role: "agen", Status: "active", AgentID: &branchA}
	agentBActor := &auth.User{ID: agentB, Role: "agen", Status: "active", AgentID: &branchB}
	server := &Server{mux: http.NewServeMux(), database: database, limiter: newLimiter()}
	server.registerTransactionImportRoutes()
	request := func(actor *auth.User, method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r = r.WithContext(withState(r.Context(), &requestState{User: actor, Locale: "id"}))
		w := httptest.NewRecorder()
		server.mux.ServeHTTP(w, r)
		return w
	}
	createBody := fmt.Sprintf(`{"display_name":"Agent A namespace","business_source_identity":"branch-a-%d","agent_scope_id":%d,"transaction_ref_unique":true}`, agentA, agentB)
	created := request(agentAActor, http.MethodPost, "/api/v1/agent/transaction-imports/namespaces", createBody)
	if created.Code != http.StatusCreated {
		t.Fatalf("Agent A namespace create returned %d: %s", created.Code, created.Body.String())
	}
	var envelope struct {
		Data transactionimport.NamespaceConfig `json:"data"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Data.ScopeID != uint64(agentA) || envelope.Data.ScopeKind != "agent" || len(envelope.Data.AllowedSourceMedia) != 1 || envelope.Data.AllowedSourceMedia[0] != "xlsx" {
		t.Fatalf("client scope/media escaped server policy: %+v", envelope.Data)
	}
	otherList := request(agentBActor, http.MethodGet, "/api/v1/agent/transaction-imports/namespaces/manage", "")
	if otherList.Code != http.StatusOK || strings.Contains(otherList.Body.String(), envelope.Data.NamespaceID) {
		t.Fatalf("Agent B namespace listing leaked Agent A record: %d %s", otherList.Code, otherList.Body.String())
	}
	otherMetadata := request(agentBActor, http.MethodGet, "/api/v1/agent/transaction-imports/template-metadata", "")
	if otherMetadata.Code != http.StatusOK || strings.Contains(otherMetadata.Body.String(), envelope.Data.NamespaceID) {
		t.Fatalf("Agent B metadata leaked Agent A namespace: %d %s", otherMetadata.Code, otherMetadata.Body.String())
	}
	patch := request(agentAActor, http.MethodPatch, "/api/v1/agent/transaction-imports/namespaces/"+envelope.Data.NamespaceID, `{"expected_version":1,"status":"disabled"}`)
	if patch.Code != http.StatusForbidden {
		t.Fatalf("Agent namespace edit returned %d, want 403: %s", patch.Code, patch.Body.String())
	}
	adminID := int64(11)
	admin := request(&auth.User{ID: adminID, Role: "admin", Status: "active", AgentID: &branchA}, http.MethodPost, "/api/v1/agent/transaction-imports/namespaces", createBody)
	if admin.Code != http.StatusForbidden {
		t.Fatalf("Admin create returned %d, want 403: %s", admin.Code, admin.Body.String())
	}
	fixturePath := filepath.Join("..", "..", "..", "docs", "design-artifacts", "IMPORT-IMPLEMENTATION-PLAN-001", "references", "template", "PrimeClassy-Import-Template-Example.xlsx")
	fixture, err := os.ReadFile(fixturePath)
	if err != nil {
		t.Fatal(err)
	}
	agentANamespaces := &transactionimport.NamespaceService{DB: database, Actor: agentAActor}
	agentACapture := transactionimport.XLSXCaptureService{DB: database, Actor: agentAActor, Namespaces: agentANamespaces, Snapshots: transactionimport.SnapshotStore{PrivateRoot: t.TempDir()}}
	sourceID := strings.ReplaceAll(envelope.Data.NamespaceID, "-", "")
	captured, err := agentACapture.CapturePreparedAtVersionWithID(ctx, envelope.Data.NamespaceID, 1, sourceID, fixture)
	if err != nil {
		t.Fatalf("Agent A capture failed: %v", err)
	}
	workerCreator := transactionimport.NewCanonicalOrderCreator(database, config.Config{})
	workerPayload := transactionimport.ConfirmedPayload{ActorID: uint64(agentB), BatchID: captured.Batch.ID, ItemID: 1, NamespaceVersion: captured.Batch.NamespaceConfigVersion}
	if _, err := workerCreator(ctx, agentBActor, captured.Batch, transactionimport.Item{ID: 1}, workerPayload); !errors.Is(err, transactionimport.ErrNamespaceConcurrency) {
		t.Fatalf("Agent B canonical worker execution returned %v, want namespace authorization failure", err)
	}
	t.Cleanup(func() {
		_, _ = conn.ExecContext(context.Background(), "DELETE FROM transaction_import_events WHERE batch_id=?", captured.Batch.ID)
		_, _ = conn.ExecContext(context.Background(), "DELETE FROM transaction_import_items WHERE batch_id=?", captured.Batch.ID)
		_, _ = conn.ExecContext(context.Background(), "DELETE FROM transaction_import_batches WHERE id=?", captured.Batch.ID)
	})
	agentBNamespaces := &transactionimport.NamespaceService{DB: database, Actor: agentBActor}
	if _, err := agentBNamespaces.Authorize(ctx, envelope.Data.NamespaceID); !errors.Is(err, transactionimport.ErrNamespaceNotFound) {
		t.Fatalf("Agent B direct namespace authorization returned %v, want hidden", err)
	}
	agentBCapture := transactionimport.XLSXCaptureService{DB: database, Actor: agentBActor, Namespaces: agentBNamespaces, Snapshots: transactionimport.SnapshotStore{PrivateRoot: t.TempDir()}}
	agentBSourceID := "1" + sourceID[1:]
	if _, err := agentBCapture.CapturePreparedAtVersionWithID(ctx, envelope.Data.NamespaceID, 1, agentBSourceID, fixture); !errors.Is(err, transactionimport.ErrNamespaceNotFound) {
		t.Fatalf("Agent B direct namespace capture returned %v, want hidden", err)
	}
	for _, action := range []struct{ method, path, body string }{
		{http.MethodGet, fmt.Sprintf("/api/v1/agent/transaction-imports/batches/%d", captured.Batch.ID), ""},
		{http.MethodPost, fmt.Sprintf("/api/v1/agent/transaction-imports/batches/%d/confirm", captured.Batch.ID), `{}`},
		{http.MethodPost, fmt.Sprintf("/api/v1/agent/transaction-imports/batches/%d/resume", captured.Batch.ID), `{}`},
		{http.MethodPost, fmt.Sprintf("/api/v1/agent/transaction-imports/batches/%d/reconcile", captured.Batch.ID), `{}`},
	} {
		if response := request(agentBActor, action.method, action.path, action.body); response.Code != http.StatusNotFound {
			t.Errorf("Agent B %s %s returned %d, want hidden: %s", action.method, action.path, response.Code, response.Body.String())
		}
	}
	deactivated := request(&auth.User{ID: 1, Role: "super_admin", Status: "active"}, http.MethodPatch, "/api/v1/agent/transaction-imports/namespaces/"+envelope.Data.NamespaceID, `{"expected_version":1,"status":"disabled"}`)
	if deactivated.Code != http.StatusOK {
		t.Fatalf("Super Admin namespace deactivation returned %d: %s", deactivated.Code, deactivated.Body.String())
	}
	if _, err := agentANamespaces.Authorize(ctx, envelope.Data.NamespaceID); !errors.Is(err, transactionimport.ErrNamespaceNotActive) {
		t.Fatalf("deactivated namespace authorization returned %v, want inactive", err)
	}
	var superID int64
	if err := conn.QueryRowContext(ctx, "SELECT u.id FROM users u JOIN roles r ON r.id=u.role_id WHERE r.slug='super_admin' AND u.status='active' LIMIT 1").Scan(&superID); err != nil {
		t.Fatal(err)
	}
	super := request(&auth.User{ID: superID, Role: "super_admin", Status: "active"}, http.MethodPost, "/api/v1/agent/transaction-imports/namespaces", fmt.Sprintf(`{"display_name":"Super Admin branch namespace","business_source_identity":"branch-b-%d","agent_scope_id":%d,"transaction_ref_unique":true}`, agentB, agentB))
	if super.Code != http.StatusCreated {
		t.Fatalf("Super Admin target branch create returned %d: %s", super.Code, super.Body.String())
	}
	var superEnvelope struct {
		Data transactionimport.NamespaceConfig `json:"data"`
	}
	if err := json.Unmarshal(super.Body.Bytes(), &superEnvelope); err != nil {
		t.Fatal(err)
	}
	if superEnvelope.Data.ScopeID != uint64(agentB) {
		t.Fatalf("Super Admin target branch scope = %d, want %d", superEnvelope.Data.ScopeID, agentB)
	}
	updated := request(&auth.User{ID: superID, Role: "super_admin", Status: "active"}, http.MethodPatch, "/api/v1/agent/transaction-imports/namespaces/"+superEnvelope.Data.NamespaceID, `{"expected_version":1,"display_name":"Renamed synthetic"}`)
	if updated.Code != http.StatusOK {
		t.Fatalf("Super Admin namespace update returned %d: %s", updated.Code, updated.Body.String())
	}
	duplicate := request(&auth.User{ID: superID, Role: "super_admin", Status: "active"}, http.MethodPost, "/api/v1/agent/transaction-imports/namespaces", fmt.Sprintf(`{"display_name":"Duplicate","business_source_identity":"branch-b-%d","agent_scope_id":%d,"transaction_ref_unique":true}`, agentB, agentB))
	if duplicate.Code != http.StatusConflict {
		t.Fatalf("duplicate create returned %d, want 409: %s", duplicate.Code, duplicate.Body.String())
	}
	for _, id := range []string{envelope.Data.NamespaceID, superEnvelope.Data.NamespaceID} {
		_, _ = conn.ExecContext(ctx, "DELETE FROM settings WHERE `key`=? AND `group`=?", transactionimport.NamespaceConfigKey+id, transactionimport.NamespaceGroup)
		_, _ = conn.ExecContext(ctx, "DELETE FROM activity_logs WHERE JSON_UNQUOTE(JSON_EXTRACT(properties,'$.namespace_id'))=?", id)
	}
	_, _ = conn.ExecContext(ctx, "DELETE FROM settings WHERE `group`=? AND `key` IN (?,?)", "import.business_source_namespace_locks", fmt.Sprintf("import:namespace:lock:agent:%d", agentA), fmt.Sprintf("import:namespace:lock:agent:%d", agentB))
}

func TestImportCanonicalTargetStateValidationMatrix(t *testing.T) {
	accepted := map[string][]string{
		"target_order_status":    {"diterima", "diproses", "dikirim", "terkirim", "dibatalkan", "pengembalian", "kembali"},
		"target_payment_status":  {"unpaid", "pending_verification", "partially_paid", "paid", "rejected"},
		"target_shipment_status": {"pending", "in_transit", "delivered"},
	}
	for field, values := range accepted {
		for _, value := range values {
			order := transactionimport.NormalizedOrder{Fields: map[string]transactionimport.FieldValue{field: {Normalized: value}}}
			if issues := validateImportTargetRequest(order, 12); len(issues) != 0 {
				t.Errorf("supported target %s=%s rejected: %+v", field, value, issues)
			}
		}
	}
	for field, values := range map[string][]string{"target_order_status": {"cancelled", "returned", "completed"}, "target_payment_status": {"settled_by_source", "paid_by_excel"}, "target_shipment_status": {"courier_delivered", "returned"}} {
		for _, value := range values {
			order := transactionimport.NormalizedOrder{Fields: map[string]transactionimport.FieldValue{field: {Normalized: value}}}
			issues := validateImportTargetRequest(order, 12)
			if len(issues) != 1 || issues[0].Code != "target_state_invalid" || issues[0].Row != 12 {
				t.Errorf("unsupported target %s=%s not blocked with row context: %+v", field, value, issues)
			}
		}
	}
	for _, fields := range []map[string]string{
		{"target_order_status": "diproses", "target_payment_status": "paid", "target_shipment_status": "delivered"},
		{"target_order_status": "terkirim", "target_payment_status": "unpaid", "target_shipment_status": "pending"},
		{"target_order_status": "diterima", "target_payment_status": "partially_paid", "target_shipment_status": "in_transit"},
	} {
		normalized := make(map[string]transactionimport.FieldValue, len(fields))
		for field, value := range fields {
			normalized[field] = transactionimport.FieldValue{Normalized: value}
		}
		if issues := validateImportTargetRequest(transactionimport.NormalizedOrder{Fields: normalized}, 13); len(issues) != 0 {
			t.Errorf("target combination unexpectedly rejected: %+v (%v)", issues, fields)
		}
	}
}
