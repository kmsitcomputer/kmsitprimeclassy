import { http } from './client'
import type { ApiEnvelope } from './client'

export interface WebsiteSettings {
  site_title: string
  site_slogan: string
  site_contact_email: string
  site_contact_phone: string
  site_address: string
  site_seo_title: string
  site_seo_description: string
  site_seo_keywords: string
  site_about: string
  site_logo_media_id: number | null
  site_favicon_media_id: number | null
  logo_url: string | null
  favicon_url: string | null
  transaction_import_namespaces?: Array<{
    namespace_id: string
    display_name: string
    business_source_identity: string
    scope_kind: 'agent' | 'account'
    scope_id: number
    owner_user_id: number
    config_version: number
    allowed_source_media: string[]
    google_source_grants?: Array<{ google_source_id: string; spreadsheet_id: string; sheet_ids: number[]; sheet_titles: string[]; roles: string[] }>
  }>
}

export type TransactionImportNamespaceAction =
  | { action: 'create'; namespace_id: string; display_name: string; business_source_identity: string; scope_kind: 'agent' | 'account'; scope_id: number; owner_user_id: number; allowed_source_media: string[]; google_source_grants?: Array<{ google_source_id: string; spreadsheet_id: string; sheet_ids: number[]; sheet_titles: string[]; roles: string[] }>; reference_policy: { transaction_ref_unique: boolean; invoice_references_unique: boolean; invoice_fallback_allowed: boolean } }
  | { action: 'update'; namespace_id: string; expected_version: number; display_name?: string; status?: 'active' | 'disabled' | 'retired'; allowed_source_media?: string[]; google_source_grants?: Array<{ google_source_id: string; spreadsheet_id: string; sheet_ids: number[]; sheet_titles: string[]; roles: string[] }> }

/** Public, unauthenticated, cached server-side — the same shape as admin settings (none of these fields are secret). */
export async function getPublicSettings() {
  const { data } = await http.get<ApiEnvelope<WebsiteSettings>>('/settings')
  return data.data
}

export async function getAdminSettings() {
  const { data } = await http.get<ApiEnvelope<WebsiteSettings>>('/admin/settings')
  return data.data
}

export async function updateSettings(payload: Partial<Omit<WebsiteSettings, 'site_contact_email' | 'transaction_import_namespaces'>> & { site_contact_email?: string | null; transaction_import_namespace?: TransactionImportNamespaceAction }) {
  const { data } = await http.put<ApiEnvelope<WebsiteSettings>>('/admin/settings', payload)
  return data.data
}
