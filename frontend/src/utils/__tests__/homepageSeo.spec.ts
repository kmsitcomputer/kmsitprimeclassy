import { describe, expect, it } from 'vitest'
import { homepageSeo } from '../homepageSeo'

describe('homepage SEO settings', () => {
  it('uses configured title and description in Indonesian', () => {
    expect(homepageSeo({ seoTitle: '  Toko Utama  ', seoDescription: ' Deskripsi toko ' }, 'id')).toEqual({
      title: 'Toko Utama',
      description: 'Deskripsi toko',
    })
  })

  it('keeps the default title and description when settings are blank', () => {
    expect(homepageSeo({ seoTitle: '', seoDescription: '' }, 'id')).toEqual({
      title: 'Prime Classy Cake & Cookies',
      description: 'Toko kue dan kukis Prime Classy — pesan online, kirim ke seluruh Indonesia.',
    })
  })

  it('does not publish an untranslated description for another locale', () => {
    expect(homepageSeo({ seoTitle: 'Homepage SEO', seoDescription: 'Bahasa Indonesia' }, 'en')).toEqual({
      title: 'Homepage SEO',
      description: null,
    })
  })
})
