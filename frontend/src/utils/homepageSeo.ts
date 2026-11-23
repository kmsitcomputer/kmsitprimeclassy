const fallbackTitle = 'Prime Classy Cake & Cookies'
const fallbackDescription = 'Toko kue dan kukis Prime Classy — pesan online, kirim ke seluruh Indonesia.'

type SiteSeoSettings = {
  seoTitle?: string | null
  seoDescription?: string | null
}

export function homepageSeo(settings: SiteSeoSettings, locale: string) {
  const configuredDescription = settings.seoDescription?.trim()

  return {
    title: settings.seoTitle?.trim() || fallbackTitle,
    // The configured description has no translation field, so publish it only in the default Indonesian locale.
    description: locale === 'id' ? configuredDescription || fallbackDescription : null,
  }
}
