import { http } from './client'
import type { ApiEnvelope } from './client'

export interface ImportNamespace {
  namespace_id: string
  display_name: string
  config_version: number
  allowed_source_media: string[]
  google_source_grants?: Array<{ google_source_id: string; sheet_titles: string[] }>
  status?: string
  scope_kind?: string
  scope_id?: number
}

export interface ManagedImportNamespaces { namespaces: ImportNamespace[]; agent_scopes: Array<{agent_id:number;name:string}>; actor_role:string }

export async function getManagedImportNamespaces() {
  const { data } = await http.get<ApiEnvelope<ManagedImportNamespaces>>('/agent/transaction-imports/namespaces/manage')
  return data.data
}

export async function createImportNamespace(input:{display_name:string;business_source_identity:string;agent_scope_id?:number;transaction_ref_unique:boolean}) {
  const { data } = await http.post<ApiEnvelope<ImportNamespace>>('/agent/transaction-imports/namespaces',input)
  return data.data
}

export async function updateImportNamespace(id:string,input:{expected_version:number;display_name?:string;status?:string}) {
  const { data } = await http.patch<ApiEnvelope<ImportNamespace>>(`/agent/transaction-imports/namespaces/${encodeURIComponent(id)}`,input)
  return data.data
}

export interface ImportTemplateMetadata {
  contract_version: string
  worksheets: string[]
  fields: Array<Record<string, unknown>>
  business_namespaces: ImportNamespace[]
  templates?: { blank: string; example: string }
  google_sheets_available?: boolean
  example_available?: boolean
}

export interface ImportCapture {
  batch_id: number
  source_id: string
  media_type?: 'xlsx' | 'google_sheets'
  fingerprint: string
  state: string
  namespace_config_version: number
  prepared_order_count: number
  structural_issues?: Array<{ code: string; message: string; row?: number; field?: string }>
}

export async function getImportTemplateMetadata() {
  const { data } = await http.get<ApiEnvelope<ImportTemplateMetadata>>('/agent/transaction-imports/template-metadata')
  return data.data
}

export async function downloadImportTemplate(kind: 'blank' | 'example') {
  const { data } = await http.get<Blob>(`/agent/transaction-imports/templates/${kind}`, { responseType: 'blob' })
  const url = URL.createObjectURL(data)
  const anchor = document.createElement('a')
  anchor.href = url
  anchor.download = kind === 'blank' ? 'PrimeClassy-Import-Template.xlsx' : 'PrimeClassy-Import-Template-Example.xlsx'
  anchor.click()
  URL.revokeObjectURL(url)
}

export async function getImportHistory() {
  const { data } = await http.get<ApiEnvelope<{ batches: Array<Record<string, unknown>> }>>('/agent/transaction-imports/history')
  return data.data
}

export async function captureTransactionWorkbook(file: File, namespace: ImportNamespace, idempotencyKey: string) {
  const form = new FormData()
  form.append('file', file)
  form.append('business_namespace_id', namespace.namespace_id)
  form.append('namespace_config_version', String(namespace.config_version))
  const { data } = await http.post<ApiEnvelope<ImportCapture>>('/agent/transaction-imports/sources/xlsx', form, {
    headers: { 'Idempotency-Key': idempotencyKey },
  })
  return data.data
}

export async function captureGoogleTransactionSheet(namespace: ImportNamespace, googleSourceID: string, idempotencyKey: string) {
  const { data } = await http.post<ApiEnvelope<ImportCapture>>('/agent/transaction-imports/sources/google-sheets', {
    business_namespace_id: namespace.namespace_id,
    google_source_id: googleSourceID,
  }, { headers: { 'Idempotency-Key': idempotencyKey } })
  return data.data
}

export async function getTransactionImportBatch(batchId: number) {
  const { data } = await http.get<ApiEnvelope<Record<string, unknown>>>(`/agent/transaction-imports/batches/${batchId}`)
  return data.data
}

export async function getTransactionImportPreview(batchId: number) {
  const { data } = await http.get<ApiEnvelope<TransactionImportPreview>>(`/agent/transaction-imports/batches/${batchId}/preview`)
  return data.data
}

export interface TransactionImportPreview {
  preview_id: string
  preview_token: string
  preview_version: number
  versions: { source_version: string; mapping_version: number; validation_version: number; resolution_version: number; preview_version: number }
  state: string
  issues?: Array<{ code: string; message: string }>
  mapping?: ImportMappingEntry[]
  mapping_issues?: Array<{ code: string; message: string; sheet?: string; field?: string }>
  source_sheets?: Array<{ source_sheet_role: string; source_sheet: string; headers: Array<{ source_header: string; column: number; sample: string }> }>
  fields?: Array<{ worksheet_display_name: string; display_header: string; canonical_field: string; existing_technical_header_alias?: string; required: boolean; description?: string }>
  transactions: Array<{ occurrence_id: string; source_reference: string; buyer_type?: string; classification: string; canonical_quote?: Record<string, unknown> | null; payment_declarations?: Array<{ source_payment_ref: string; event_type: string; payment_method: string; amount: string; declared_event_date: string; evidence_ref: string; source_event_status: string }>; payment_handoff?: { state: string; verified: boolean }; issues: Array<{ code: string; field?: string; message: string }> }>
}

export interface ImportMappingEntry {
  source_sheet: string
  source_sheet_role?: string
  source_header: string
  canonical_field: string
  accepted_alias: boolean
}

export async function getTransactionImportSource(sourceID: string) {
  const { data } = await http.get<ApiEnvelope<{ source_id: string; sheets: Array<{ sheet_id: string; title: string; headers: string[]; sample_rows: string[][] }> }>>(`/agent/transaction-imports/sources/${encodeURIComponent(sourceID)}`)
  return data.data
}

export async function validateTransactionImportMapping(batchId: number, mapping: ImportMappingEntry[], expectedMappingVersion = 1, suggest = false) {
  const { data } = await http.post<ApiEnvelope<Record<string, unknown>>>(`/agent/transaction-imports/batches/${batchId}/validate`, {
    mapping, expected_mapping_version: expectedMappingVersion, suggest,
  })
  return data.data
}

export async function confirmTransactionImport(batchId: number, preview: TransactionImportPreview, occurrenceIDs: string[]) {
  const key = crypto.randomUUID()
  const { data } = await http.post<ApiEnvelope<{ execution_job_id: string; state: string; accepted: number; rejected: number }>>(
    `/agent/transaction-imports/batches/${batchId}/confirm`,
    { preview_id: preview.preview_id, confirmation_token: preview.preview_token, versions: preview.versions, occurrence_ids: occurrenceIDs },
    { headers: { 'Idempotency-Key': key, 'If-Match': `"${preview.preview_id}"` } },
  )
  return data.data
}

export async function resolveTransactionImportEntity(batchId: number, preview: TransactionImportPreview, input: { occurrence_id: string; field: 'buyer' | 'crm_customer' | 'product' | 'variation' | 'sales' | 'korsal' | 'voucher' | 'region'; canonical_entity_id: string; target_ref?: string; target_field?: string; reason: string }) {
  const key = crypto.randomUUID()
  const version = preview.versions.resolution_version
  const { data } = await http.post<ApiEnvelope<{ occurrence_id: string; resolution_version: number; validation_state: string }>>(
    `/agent/transaction-imports/batches/${batchId}/resolutions`,
    { ...input, expected_resolution_version: version },
    { headers: { 'Idempotency-Key': key, 'If-Match': `"${version}"` } },
  )
  return data.data
}

export async function downloadTransactionImportReport(batchId: number) {
  const { data } = await http.get<Blob>(`/agent/transaction-imports/batches/${batchId}/report`, { responseType: 'blob' })
  return data
}

export async function resumeTransactionImport(batchId: number, preview: TransactionImportPreview, occurrenceIDs: string[], reason: string) {
  const { data } = await http.post<ApiEnvelope<{ accepted_occurrences: number; state: string }>>(
    `/agent/transaction-imports/batches/${batchId}/resume`,
    { occurrence_ids: occurrenceIDs, expected_versions: preview.versions, reason },
    { headers: { 'Idempotency-Key': crypto.randomUUID() } },
  )
  return data.data
}

export async function reconcileTransactionImport(batchId: number, preview: TransactionImportPreview, occurrenceIDs: string[]) {
  const { data } = await http.post<ApiEnvelope<{ occurrences: Array<{ item_id: number; classification: string; canonical_order_id?: number }> }>>(
    `/agent/transaction-imports/batches/${batchId}/reconcile`,
    { occurrence_ids: occurrenceIDs, expected_versions: preview.versions },
    { headers: { 'Idempotency-Key': crypto.randomUUID() } },
  )
  return data.data
}

export async function submitTransactionImportEvidence(batchId: number, itemId: number, sourcePaymentRef: string, proof: File) {
  const form = new FormData()
  form.append('source_payment_ref', sourcePaymentRef)
  form.append('proof', proof)
  const { data } = await http.post<ApiEnvelope<{ transaction: Record<string, unknown> }>>(
    `/agent/transaction-imports/batches/${batchId}/items/${itemId}/evidence`, form,
  )
  return data.data
}
