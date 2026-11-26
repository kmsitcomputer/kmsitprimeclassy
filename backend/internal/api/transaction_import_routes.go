package api

import (
	"net/http"
	"time"
)

const transactionImportActors = "super_admin,agen,admin"
const transactionImportNamespaceManagers = "super_admin,agen"

func (s *Server) registerTransactionImportRoutes() {
	base := "/api/v1/agent/transaction-imports"
	s.mux.Handle("GET "+base+"/template-metadata", chain(http.HandlerFunc(s.handleTransactionImportTemplateMetadata), RequireAuth, RequireRole(transactionImportActors), requireActiveImportActor, s.RequireAgentLinked))
	s.mux.Handle("GET "+base+"/namespaces/manage", chain(http.HandlerFunc(s.handleTransactionImportNamespaceList), RequireAuth, RequireRole(transactionImportNamespaceManagers), requireActiveImportActor, s.RequireAgentLinked))
	s.mux.Handle("POST "+base+"/namespaces", chain(http.HandlerFunc(s.handleTransactionImportNamespaceCreate), RequireAuth, RequireRole(transactionImportNamespaceManagers), requireActiveImportActor, s.RequireAgentLinked, s.Throttle(10, time.Minute)))
	s.mux.Handle("PATCH "+base+"/namespaces/{namespace}", chain(http.HandlerFunc(s.handleTransactionImportNamespaceUpdate), RequireAuth, RequireRole("super_admin"), requireActiveImportActor, s.RequireAgentLinked, s.Throttle(20, time.Minute)))
	s.mux.Handle("GET "+base+"/templates/{template}", chain(http.HandlerFunc(s.handleTransactionImportTemplateDownload), RequireAuth, RequireRole(transactionImportActors), requireActiveImportActor, s.RequireAgentLinked, s.Throttle(10, time.Minute)))
	s.mux.Handle("POST "+base+"/sources/xlsx", chain(http.HandlerFunc(s.handleTransactionImportXLSXCapture), RequireAuth, RequireRole(transactionImportActors), requireActiveImportActor, s.RequireAgentLinked, s.Throttle(5, time.Minute)))
	// Google import remains unavailable until the read grant and OAuth scope readiness gates pass.
	s.mux.Handle("POST "+base+"/sources/google-sheets", chain(http.HandlerFunc(s.handleTransactionImportGoogleCapture), RequireAuth, RequireRole(transactionImportActors), requireActiveImportActor, s.RequireAgentLinked, s.Throttle(5, time.Minute)))
	s.mux.Handle("GET "+base+"/history", chain(http.HandlerFunc(s.handleTransactionImportHistory), RequireAuth, RequireRole(transactionImportActors), requireActiveImportActor, s.RequireAgentLinked))
	s.mux.Handle("POST "+base+"/batches", chain(http.HandlerFunc(s.handleTransactionImportCreateBatch), RequireAuth, RequireRole(transactionImportActors), requireActiveImportActor, s.RequireAgentLinked, s.Throttle(10, time.Minute)))
	s.mux.Handle("GET "+base+"/batches/{batch}", chain(http.HandlerFunc(s.handleTransactionImportBatch), RequireAuth, RequireRole(transactionImportActors), requireActiveImportActor, s.RequireAgentLinked))
	s.mux.Handle("GET "+base+"/batches/{batch}/items/{item}", chain(http.HandlerFunc(s.handleTransactionImportItem), RequireAuth, RequireRole(transactionImportActors), requireActiveImportActor, s.RequireAgentLinked))
	s.mux.Handle("GET "+base+"/batches/{batch}/preview", chain(http.HandlerFunc(s.handleTransactionImportPreview), RequireAuth, RequireRole(transactionImportActors), requireActiveImportActor, s.RequireAgentLinked))
	s.mux.Handle("GET "+base+"/sources/{source}", chain(http.HandlerFunc(s.handleTransactionImportSource), RequireAuth, RequireRole(transactionImportActors), requireActiveImportActor, s.RequireAgentLinked))
	s.mux.Handle("GET "+base+"/batches/{batch}/report", chain(http.HandlerFunc(s.handleTransactionImportReport), RequireAuth, RequireRole(transactionImportActors), requireActiveImportActor, s.RequireAgentLinked))
	s.mux.Handle("POST "+base+"/batches/{batch}/validate", chain(http.HandlerFunc(s.handleTransactionImportValidate), RequireAuth, RequireRole(transactionImportActors), requireActiveImportActor, s.RequireAgentLinked, s.Throttle(20, time.Minute)))
	s.mux.Handle("POST "+base+"/batches/{batch}/confirm", chain(http.HandlerFunc(s.handleTransactionImportConfirm), RequireAuth, RequireRole(transactionImportActors), requireActiveImportActor, s.RequireAgentLinked, s.Throttle(10, time.Minute)))
	s.mux.Handle("POST "+base+"/batches/{batch}/resume", chain(http.HandlerFunc(s.handleTransactionImportResume), RequireAuth, RequireRole(transactionImportActors), requireActiveImportActor, s.RequireAgentLinked, s.Throttle(10, time.Minute)))
	s.mux.Handle("POST "+base+"/batches/{batch}/reconcile", chain(http.HandlerFunc(s.handleTransactionImportReconcile), RequireAuth, RequireRole(transactionImportActors), requireActiveImportActor, s.RequireAgentLinked, s.Throttle(10, time.Minute)))
	s.mux.Handle("POST "+base+"/batches/{batch}/resolutions", chain(http.HandlerFunc(s.handleTransactionImportResolution), RequireAuth, RequireRole(transactionImportActors), requireActiveImportActor, s.RequireAgentLinked, s.Throttle(20, time.Minute)))
	s.mux.Handle("POST "+base+"/batches/{batch}/items/{item}/evidence", chain(http.HandlerFunc(s.handleTransactionImportEvidence), RequireAuth, RequireRole(transactionImportActors), requireActiveImportActor, s.RequireAgentLinked, s.Throttle(10, time.Minute)))
}

func requireActiveImportActor(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, _, ok := transactionImportScope(UserFrom(r.Context())); !ok {
			writeError(w, r, forbiddenError(r.Context()))
			return
		}
		next.ServeHTTP(w, r)
	})
}
