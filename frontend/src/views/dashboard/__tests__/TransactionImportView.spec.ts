import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'

const authRole = vi.hoisted(() => ({ value: 'agen' }))
const api = vi.hoisted(() => ({
  getImportTemplateMetadata: vi.fn(),
  getImportHistory: vi.fn(),
  getManagedImportNamespaces: vi.fn(),
  createImportNamespace: vi.fn(),
  updateImportNamespace: vi.fn(),
  getTransactionImportBatch: vi.fn(),
  getTransactionImportPreview: vi.fn(),
  downloadImportTemplate: vi.fn(),
}))
vi.mock('@/api/transactionImport', () => api)
vi.mock('@/layouts/DashboardLayout.vue', () => ({ default: { template: '<div><slot /></div>' } }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ user: { role: authRole.value } }) }))

afterEach(() => { authRole.value = 'agen' })

import TransactionImportView from '../TransactionImportView.vue'

const namespace = (id: string, media = ['xlsx']) => ({
  namespace_id: id,
  display_name: `Cabang ${id}`,
  config_version: 3,
  allowed_source_media: media,
  google_source_grants: [],
})

describe('TransactionImportView namespace choice', () => {
  it('shows the scope-aware overview first, then opens the source workflow on demand', async () => {
    api.getImportTemplateMetadata.mockResolvedValue({
      contract_version: 'v1', worksheets: [], fields: [],
      business_namespaces: [namespace('agent-scope')], google_sheets_available: false,
    })
    api.getImportHistory.mockResolvedValue({ batches: [] })

    const wrapper = mount(TransactionImportView)
    await flushPromises()

    expect(wrapper.get('h1').text()).toBe('Import transaksi')
    expect(wrapper.text()).toContain('Mulai dari data.')
    expect(wrapper.text()).toContain('BATCH DALAM SCOPE')
    expect(wrapper.find('[aria-label="Tahapan import"]').exists()).toBe(false)
    expect(wrapper.find('#import-source').exists()).toBe(false)
    const start = wrapper.findAll('button').find(button => button.text().includes('Buat import baru'))
    await start?.trigger('click')
    await flushPromises()

    expect(wrapper.find('[aria-label="Tahapan import"]').exists()).toBe(true)
    expect(wrapper.find('#import-source').exists()).toBe(true)
  })

  it('automatically selects the only source-compatible namespace for the signed-in Agent', async () => {
    api.getImportTemplateMetadata.mockResolvedValue({
      contract_version: 'v1', worksheets: [], fields: [],
      business_namespaces: [namespace('agent-scope')],
      google_sheets_available: false,
    })
    api.getImportHistory.mockResolvedValue({ batches: [] })

    const wrapper = mount(TransactionImportView)
    await flushPromises()
    await wrapper.findAll('button').find(button => button.text().includes('Buat import baru'))?.trigger('click')
    await flushPromises()

    const selector = wrapper.get('select[required]')
    expect((selector.element as HTMLSelectElement).value).toBe('agent-scope')
    expect(wrapper.text()).toContain('dipilih otomatis')
  })

  it('does not invent a default when no namespace is authorized and explains the setup dependency', async () => {
    api.getImportTemplateMetadata.mockResolvedValue({
      contract_version: 'v1', worksheets: [], fields: [],
      business_namespaces: [],
      google_sheets_available: false,
    })
    api.getImportHistory.mockResolvedValue({ batches: [] })

    const wrapper = mount(TransactionImportView)
    await flushPromises()
    await wrapper.findAll('button').find(button => button.text().includes('Buat import baru'))?.trigger('click')
    await flushPromises()

    const selector = wrapper.get('select[required]')
    expect((selector.element as HTMLSelectElement).value).toBe('')
    expect(wrapper.text()).toContain('Buka Kelola namespace untuk membuat namespace cabang Anda')
    expect(wrapper.findAll('button').find(button => button.text().includes('Capture XLSX'))?.attributes('disabled')).toBeDefined()
  })

  it('keeps explicit choice when multiple authorized namespaces are available', async () => {
    api.getImportTemplateMetadata.mockResolvedValue({
      contract_version: 'v1', worksheets: [], fields: [],
      business_namespaces: [namespace('agent-one'), namespace('agent-two')],
      google_sheets_available: false,
    })
    api.getImportHistory.mockResolvedValue({ batches: [] })

    const wrapper = mount(TransactionImportView)
    await flushPromises()
    await wrapper.findAll('button').find(button => button.text().includes('Buat import baru'))?.trigger('click')
    await flushPromises()

    expect((wrapper.get('select[required]').element as HTMLSelectElement).value).toBe('')
    expect(wrapper.text()).toContain('Pilih namespace')
  })
})

describe('TransactionImportView namespace creation', () => {
  it('lets an Agent create an XLSX namespace without sending a branch target', async () => {
    api.getImportTemplateMetadata.mockResolvedValue({ contract_version:'v1',worksheets:[],fields:[],business_namespaces:[],google_sheets_available:false })
    api.getImportHistory.mockResolvedValue({ batches:[] })
    api.getManagedImportNamespaces.mockResolvedValue({namespaces:[],agent_scopes:[],actor_role:'agen'})
    api.createImportNamespace.mockResolvedValue({...namespace('new-agent-ns'),status:'active'})
    const wrapper=mount(TransactionImportView);await flushPromises()
    await wrapper.findAll('button').find(button=>button.text().includes('Buat import baru'))?.trigger('click');await flushPromises()
    await wrapper.find('button[aria-expanded]').trigger('click')
    await wrapper.get('input[required][maxlength="255"]').setValue('Cabang sendiri')
    const identity=wrapper.findAll('input[maxlength="255"]')[1]
    await identity!.setValue('source-own-branch')
    await wrapper.get('input[type="checkbox"]').setValue(true)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(api.createImportNamespace).toHaveBeenCalledWith(expect.objectContaining({display_name:'Cabang sendiri',business_source_identity:'source-own-branch',transaction_ref_unique:true}))
    expect(api.createImportNamespace.mock.calls[0]?.[0].agent_scope_id).toBeUndefined()
    expect(wrapper.find('select[required]').element).toBeTruthy()
  })

  it('shows the canonical Agent branch selector to Super Admin', async () => {
    authRole.value='super_admin'
    api.getImportTemplateMetadata.mockResolvedValue({contract_version:'v1',worksheets:[],fields:[],business_namespaces:[],google_sheets_available:false})
    api.getImportHistory.mockResolvedValue({batches:[]})
    api.getManagedImportNamespaces.mockResolvedValue({namespaces:[],agent_scopes:[{agent_id:81,name:'Agen 81'},{agent_id:92,name:'Agen 92'}],actor_role:'super_admin'})
    const wrapper=mount(TransactionImportView);await flushPromises()
    await wrapper.findAll('button').find(button=>button.text().includes('Buat import baru'))?.trigger('click');await flushPromises()
    await wrapper.get('button[aria-expanded]').trigger('click')
    const target=wrapper.get('form select[required]')
    expect(target.text()).toContain('Agen 81')
    expect(target.text()).toContain('Agen 92')
  })

  it('keeps a large namespace list bounded and searchable', async () => {
    authRole.value='super_admin'
    api.getImportTemplateMetadata.mockResolvedValue({contract_version:'v1',worksheets:[],fields:[],business_namespaces:[],google_sheets_available:false})
    api.getImportHistory.mockResolvedValue({batches:[]})
    api.getManagedImportNamespaces.mockResolvedValue({namespaces:Array.from({length:8},(_,i)=>({...namespace(`ns-${i}`),display_name:i===7?'Target cabang':'Cabang '+i,status:'active',scope_id:81})),agent_scopes:[],actor_role:'super_admin'})
    const wrapper=mount(TransactionImportView);await flushPromises()
    await wrapper.findAll('button').find(button=>button.text().includes('Buat import baru'))?.trigger('click');await flushPromises()
    await wrapper.get('button[aria-expanded]').trigger('click')
    expect(wrapper.get('ul').classes()).toContain('max-h-64')
    await wrapper.get('input[aria-label="Cari namespace"]').setValue('Target cabang')
    expect(wrapper.findAll('ul li')).toHaveLength(1)
    expect(wrapper.text()).toContain('Target cabang')
  })

  it('does not offer reactivation for a disabled namespace because lifecycle is one-way', async () => {
    authRole.value='super_admin'
    api.getImportTemplateMetadata.mockResolvedValue({contract_version:'v1',worksheets:[],fields:[],business_namespaces:[],google_sheets_available:false})
    api.getImportHistory.mockResolvedValue({batches:[]})
    api.getManagedImportNamespaces.mockResolvedValue({namespaces:[{...namespace('disabled-ns'),status:'disabled',scope_id:81}],agent_scopes:[],actor_role:'super_admin'})
    const wrapper=mount(TransactionImportView);await flushPromises()
    await wrapper.findAll('button').find(button=>button.text().includes('Buat import baru'))?.trigger('click');await flushPromises()
    await wrapper.get('button[aria-expanded]').trigger('click')
    expect(wrapper.text()).toContain('Nonaktif · tidak dapat diaktifkan kembali')
    expect(wrapper.findAll('button').some(button=>button.text().includes('Aktifkan'))).toBe(false)
    expect(api.updateImportNamespace).not.toHaveBeenCalled()
  })
})

describe('TransactionImportView renamed worksheet mapping', () => {
  it('suggests exact approved header matches after the user explicitly selects the worksheet role', async () => {
    api.getImportTemplateMetadata.mockResolvedValue({
      contract_version: 'v1', worksheets: [], fields: [],
      business_namespaces: [namespace('agent-scope')], google_sheets_available: false,
    })
    api.getImportHistory.mockResolvedValue({ batches: [] })

    const wrapper = mount(TransactionImportView)
    await flushPromises()
    const view = wrapper.vm as unknown as {
      sourceSheets: Array<{ source_sheet: string; source_sheet_role: string; headers: Array<{ source_header: string; column: number; sample: string }> }>
      fieldDefinitions: Array<{ worksheet_display_name: string; display_header: string; canonical_field: string; required: boolean }>
      mappingEntries: Array<{ source_sheet: string; source_sheet_role: string; source_header: string; canonical_field: string; accepted_alias: boolean }>
      setSheetRole: (sheet: string, role: string) => void
    }
    view.fieldDefinitions = [{ worksheet_display_name: 'Pesanan', display_header: 'Nomor Transaksi', canonical_field: 'transaction_ref', required: true }]
    view.sourceSheets = [{ source_sheet: 'Sheet-Orders', source_sheet_role: '', headers: [{ source_header: 'Nomor Transaksi', column: 0, sample: 'T-1' }] }]

    view.setSheetRole('Sheet-Orders', 'Pesanan')

    expect(view.mappingEntries).toEqual([{ source_sheet: 'Sheet-Orders', source_sheet_role: 'Pesanan', source_header: 'Nomor Transaksi', canonical_field: 'transaction_ref', accepted_alias: false }])
  })

  it('uses accessible worksheet tabs while retaining mappings on other sheets', async () => {
    api.getImportTemplateMetadata.mockResolvedValue({ contract_version:'v1',worksheets:[],fields:[],business_namespaces:[],google_sheets_available:false })
    api.getImportHistory.mockResolvedValue({ batches:[] })
    const wrapper=mount(TransactionImportView);await flushPromises()
    const view=wrapper.vm as unknown as {
      selectedBatch:Record<string,unknown>|null
      preview:Record<string,unknown>|null
      sourceSheets:Array<{source_sheet:string;source_sheet_role:string;headers:Array<{source_header:string;column:number;sample:string}>}>
      fieldDefinitions:Array<{worksheet_display_name:string;display_header:string;canonical_field:string;required:boolean}>
      mappingEntries:Array<{source_sheet:string;source_sheet_role:string;source_header:string;canonical_field:string;accepted_alias:boolean}>
      mappingValue:(role:string,header:string)=>string
    }
    view.selectedBatch={batch:{id:23,state:'needs_mapping'}}
    view.preview={state:'needs_mapping',transactions:[]}
    view.sourceSheets=[
      {source_sheet:'Orders Custom',source_sheet_role:'Pesanan',headers:[{source_header:'Ref',column:0,sample:'T-1'}]},
      {source_sheet:'PaymentEvents',source_sheet_role:'Pembayaran',headers:[{source_header:'Payment Ref',column:0,sample:'P-1'}]},
    ]
    view.fieldDefinitions=[
      {worksheet_display_name:'Pesanan',display_header:'Referensi',canonical_field:'transaction_ref',required:true},
      {worksheet_display_name:'Pembayaran',display_header:'Referensi pembayaran',canonical_field:'payment_ref',required:true},
    ]
    view.mappingEntries=[{source_sheet:'Orders Custom',source_sheet_role:'Pesanan',source_header:'Ref',canonical_field:'transaction_ref',accepted_alias:true}]
    await flushPromises()

    const tabs=wrapper.findAll('[role="tab"]')
    expect(tabs).toHaveLength(2)
    expect(tabs[0]?.attributes('aria-selected')).toBe('true')
    expect(tabs[0]?.attributes('tabindex')).toBe('0')
    expect(tabs[1]?.attributes('tabindex')).toBe('-1')
    expect(wrapper.find('[role="tablist"]').attributes('aria-orientation')).toBe('horizontal')
    expect(wrapper.find('[role="tabpanel"] select[aria-label="Field kanonis untuk Ref pada worksheet Orders Custom"]').isVisible()).toBe(true)
    await tabs[0]!.trigger('keydown', { key:'ArrowRight' })
    await flushPromises()
    expect(tabs[1]?.attributes('aria-selected')).toBe('true')
    expect(tabs[0]?.attributes('tabindex')).toBe('-1')
    expect(tabs[1]?.attributes('tabindex')).toBe('0')
    expect(wrapper.find('[role="tabpanel"] select[aria-label="Field kanonis untuk Payment Ref pada worksheet PaymentEvents"]').isVisible()).toBe(true)
    await tabs[0]!.trigger('click')
    expect(view.mappingValue('Pesanan','Ref')).toBe('transaction_ref')
    const orderRow=wrapper.findAll('tbody tr').find(row=>row.text().includes('Ref'))
    expect(orderRow?.text()).toContain('Wajib')
    expect(orderRow?.text()).toContain('Alias manual disetujui')
    await wrapper.findAll('button').find(button=>button.text()==='Reset mapping')?.trigger('click')
    expect(view.mappingValue('Pesanan','Ref')).toBe('')
  })
})

describe('TransactionImportView history summary', () => {
  it('derives status totals from the scoped persisted history response', async () => {
    api.getImportTemplateMetadata.mockResolvedValue({ contract_version:'v1',worksheets:[],fields:[],business_namespaces:[],google_sheets_available:false })
    api.getImportHistory.mockResolvedValue({ batches:[
      {id:1,state:'completed',source_media:'xlsx'},
      {id:2,state:'completed_with_attention',source_media:'xlsx'},
      {id:3,state:'processing',source_media:'google_sheets'},
    ] })
    const wrapper=mount(TransactionImportView);await flushPromises()
    await (wrapper.vm as unknown as {toggleHistory:()=>void}).toggleHistory()
    await flushPromises()
    const stats=wrapper.find('.history-summary')
    expect(stats.text()).toContain('3')
    expect(stats.text()).toContain('2')
    expect(stats.text()).toContain('1')
    expect(wrapper.get('[role="region"][aria-label^="Tabel riwayat"]').attributes('tabindex')).toBe('0')
    const view=wrapper.vm as unknown as {selectedBatch:Record<string,unknown>|null;preview:Record<string,unknown>|null}
    view.selectedBatch={batch:{id:24,state:'previewed'}}
    view.preview={state:'previewed',transactions:[]}
    await flushPromises()
    expect(wrapper.find('#import-history').exists()).toBe(true)
    expect(wrapper.find('.preview-review').exists()).toBe(false)
  })

  it('pages scoped history results and resets to the first page when filters change', async () => {
    api.getImportTemplateMetadata.mockResolvedValue({ contract_version:'v1',worksheets:[],fields:[],business_namespaces:[],google_sheets_available:false })
    api.getImportHistory.mockResolvedValue({ batches:Array.from({length:12},(_,index)=>({id:index+1,state:'previewed',source_media:'xlsx',business_namespace_id:`namespace-${index+1}`})) })
    const wrapper=mount(TransactionImportView);await flushPromises()
    await (wrapper.vm as unknown as {toggleHistory:()=>void}).toggleHistory();await flushPromises()
    expect(wrapper.findAll('#import-history tbody tr')).toHaveLength(10)
    expect(wrapper.find('#import-history').text()).toContain('1 / 2')
    await wrapper.get('button[aria-label="Halaman berikutnya"]').trigger('click')
    expect(wrapper.findAll('#import-history tbody tr')).toHaveLength(2)
    expect(wrapper.find('#import-history tbody').text()).toContain('12')
    await wrapper.get('#history-search').setValue('namespace-2')
    await flushPromises()
    expect(wrapper.findAll('#import-history tbody tr')).toHaveLength(1)
    expect(wrapper.find('#import-history').text()).toContain('1 / 1')
  })
})

describe('TransactionImportView preview accessibility', () => {
  it('keeps the alert wrapper separate from its semantic issue list', async () => {
    api.getImportTemplateMetadata.mockResolvedValue({ contract_version:'v1',worksheets:[],fields:[],business_namespaces:[namespace('agent-scope')],google_sheets_available:false })
    api.getImportHistory.mockResolvedValue({ batches:[] })
    const wrapper=mount(TransactionImportView);await flushPromises()
    const view=wrapper.vm as unknown as {selectedBatch:Record<string,unknown>|null;preview:Record<string,unknown>|null}
    view.selectedBatch={state:'previewed',batch:{id:91,state:'previewed'}}
    view.preview={state:'previewed',issues:[{message:'Sumber belum valid'}],transactions:[]}
    await flushPromises()

    expect(wrapper.get('[role="alert"] ul li').text()).toBe('Sumber belum valid')
    expect(wrapper.find('.preview-order-list').attributes('aria-label')).toBe('Transaksi pada batch')
  })
})

describe('TransactionImportView preview summary', () => {
  it('shows evidence-based readiness and transaction cards rather than fixture counts', async () => {
    api.getImportTemplateMetadata.mockResolvedValue({ contract_version:'v1',worksheets:[],fields:[],business_namespaces:[],google_sheets_available:false })
    api.getImportHistory.mockResolvedValue({ batches:[] })
    const wrapper=mount(TransactionImportView);await flushPromises()
    const view=wrapper.vm as unknown as {selectedBatch:Record<string,unknown>|null;preview:Record<string,unknown>|null;selectedOccurrenceIDs:string[];selectedPreviewOccurrenceID:string}
    view.selectedBatch={batch:{id:24,state:'previewed'}}
    view.preview={state:'ready',transactions:[
      {occurrence_id:'occ-ready',source_reference:'TX-READY',classification:'ready',canonical_quote:{total:'Rp 125.000'},payment_declarations:[],issues:[]},
      {occurrence_id:'occ-blocked',source_reference:'TX-BLOCKED',classification:'blocked',canonical_quote:null,payment_declarations:[],issues:[{code:'buyer_not_found',field:'buyer_reference',message:'Konsumen belum ditemukan'}]},
    ]}
    view.selectedOccurrenceIDs=['occ-ready']
    view.selectedPreviewOccurrenceID='occ-blocked'
    await flushPromises()
    expect(wrapper.get('.preview-review-progress strong').text()).toBe('50%')
    expect(wrapper.findAll('.preview-order-card')).toHaveLength(2)
    expect(wrapper.find('.preview-workspace').exists()).toBe(true)
    expect(wrapper.get('.preview-order-detail h4').text()).toBe('TX-BLOCKED')
    expect(wrapper.text()).toContain('TX-READY')
    expect(wrapper.text()).toContain('TX-BLOCKED')
    expect(wrapper.text()).toContain('Konsumen belum ditemukan')
  })
})

describe('TransactionImportView preview resilience', () => {
  it('shows persisted batch details instead of a blank stepper when its source snapshot cannot be loaded', async () => {
    api.getImportTemplateMetadata.mockResolvedValue({
      contract_version: 'v1', worksheets: [], fields: [],
      business_namespaces: [namespace('agent-scope')], google_sheets_available: false,
    })
    api.getImportHistory.mockResolvedValue({ batches: [] })
    api.getTransactionImportBatch.mockResolvedValue({ batch_id: 11, state: 'source_captured', batch: { id: 11, state: 'source_captured', source_media: 'xlsx' }, items: [] })
    api.getTransactionImportPreview.mockRejectedValue(new Error('Snapshot impor tidak dapat diverifikasi.'))
    const wrapper = mount(TransactionImportView)
    await flushPromises()
    await (wrapper.vm as unknown as { openBatch: (id: number) => Promise<void> }).openBatch(11)
    await flushPromises()

    expect(wrapper.text()).toContain('Batch 11')
    expect(wrapper.text()).toContain('Status tersimpan: source_captured')
    expect(wrapper.text()).toContain('Cocokkan kolom')
    expect(wrapper.text()).toContain('Preview tidak tersedia')
    expect(wrapper.get('[role="alert"]').text()).toContain('Snapshot impor tidak dapat diverifikasi')
  })

  it('opens only resolvable findings and selects the matching canonical domain', async () => {
    api.getImportTemplateMetadata.mockResolvedValue({
      contract_version: 'v1', worksheets: [], fields: [],
      business_namespaces: [namespace('agent-scope')], google_sheets_available: false,
    })
    api.getImportHistory.mockResolvedValue({ batches: [] })
    const wrapper = mount(TransactionImportView)
    await flushPromises()
    const view = wrapper.vm as unknown as {
      selectedBatch: Record<string, unknown> | null
      preview: Record<string, unknown> | null
      filteredResolutionRows: Array<{ occurrence_id: string }>
      startResolution: (id: string) => void
      resolutionField: string
    }
    view.selectedBatch = { state: 'previewed', batch: { id: 10, state: 'previewed' } }
    view.preview = { state: 'previewed', issues: [], transactions: [
      { occurrence_id: 'TX-SKU', source_reference: 'TX-SKU', buyer_type: 'consumer', classification: 'blocked', issues: [{ code: 'sku_not_found', field: 'sku', message: 'SKU tidak dikenal' }] },
      { occurrence_id: 'TX-QUOTE', source_reference: 'TX-QUOTE', classification: 'warning', issues: [{ code: 'canonical_quote_unavailable', message: 'Kutipan belum tersedia' }] },
    ] }
    await flushPromises()

    expect(view.filteredResolutionRows.map(row => row.occurrence_id)).toEqual(['TX-SKU'])
    view.startResolution('TX-SKU')
    await flushPromises()
    expect(view.resolutionField).toBe('product')
    expect(wrapper.text()).toContain('Smart Resolution')
  })

  it('keeps rendering when an API row has a null issue list', async () => {
    api.getImportTemplateMetadata.mockResolvedValue({
      contract_version: 'v1', worksheets: [], fields: [],
      business_namespaces: [namespace('agent-scope')], google_sheets_available: false,
    })
    api.getImportHistory.mockResolvedValue({ batches: [] })

    const wrapper = mount(TransactionImportView)
    await flushPromises()
    const view = wrapper.vm as unknown as {
      selectedBatch: Record<string, unknown> | null
      preview: Record<string, unknown> | null
    }
    view.selectedBatch = { state: 'previewed', batch: { id: 9, state: 'previewed' }, items: [] }
    view.preview = {
      state: 'previewed', issues: [], transactions: [{
        occurrence_id: 'TX-1', source_reference: 'TX-1', classification: 'ready',
        canonical_quote: { total: 1000 }, payment_declarations: [], issues: null,
      }],
    }
    await flushPromises()

    expect(wrapper.text()).toContain('Preview transaksi')
    expect(wrapper.text()).toContain('Tidak ada temuan')
  })

  it('refreshes the batch status after the preview endpoint advances capture to previewed', async () => {
    api.getImportTemplateMetadata.mockResolvedValue({
      contract_version: 'v1', worksheets: [], fields: [],
      business_namespaces: [namespace('agent-scope')], google_sheets_available: false,
    })
    api.getImportHistory.mockResolvedValue({ batches: [] })
    api.getTransactionImportBatch
      .mockResolvedValueOnce({ batch_id: 9, state: 'source_captured', batch: { id: 9, state: 'source_captured' } })
      .mockResolvedValueOnce({ batch_id: 9, state: 'previewed', batch: { id: 9, state: 'previewed' } })
    api.getTransactionImportPreview.mockResolvedValue({
      state: 'validated', transactions: [{ occurrence_id: 'TX-1', classification: 'ready' }],
    })

    const wrapper = mount(TransactionImportView)
    await flushPromises()
    await (wrapper.vm as unknown as { openBatch: (id: number) => Promise<void> }).openBatch(9)
    await flushPromises()

    expect(api.getTransactionImportBatch).toHaveBeenCalledTimes(2)
    expect(wrapper.text()).toContain('Status batch: previewed')
    const confirm = wrapper.findAll('button').find(button => button.text().includes('Konfirmasi 1 transaksi siap'))
    expect(confirm?.attributes('disabled')).toBeUndefined()
  })
})
