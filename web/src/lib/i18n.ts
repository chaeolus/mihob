import i18n from "i18next"
import LanguageDetector from "i18next-browser-languagedetector"
import { initReactI18next } from "react-i18next"

export const SUPPORTED_LANGUAGES = ["zh-CN", "en-US"] as const
export type SupportedLanguage = (typeof SUPPORTED_LANGUAGES)[number]

export function normalizeLanguage(lng?: string): SupportedLanguage {
  if (!lng) return "en-US"
  return lng.toLowerCase().startsWith("zh") ? "zh-CN" : "en-US"
}

const SITE_META_CACHE_KEY = "mihob_site_meta_cache"

function readCachedSiteTitle(): string {
  try {
    const raw = localStorage.getItem(SITE_META_CACHE_KEY)
    if (!raw) return ""
    const parsed = JSON.parse(raw) as { title?: string }
    return typeof parsed.title === "string" ? parsed.title.trim() : ""
  } catch {
    return ""
  }
}

function detectInitialLanguage(): SupportedLanguage {
  try {
    const stored = localStorage.getItem("mihob_lang")
    if (stored) return normalizeLanguage(stored)
  } catch {
    // ignore storage errors
  }
  return normalizeLanguage(typeof navigator !== "undefined" ? navigator.language : "en-US")
}

async function importLocaleResource(lng: SupportedLanguage): Promise<Record<string, unknown>> {
  const mod =
    lng === "zh-CN" ? await import("@/locales/zh-CN.json") : await import("@/locales/en-US.json")
  return mod.default as Record<string, unknown>
}

export async function ensureLocaleLoaded(lng: SupportedLanguage): Promise<void> {
  if (i18n.hasResourceBundle(lng, "translation")) return
  const res = await importLocaleResource(lng)
  i18n.addResourceBundle(lng, "translation", res, true, true)
}

function syncDocumentMeta(lng: string) {
  const normalized = normalizeLanguage(lng)
  document.documentElement.lang = normalized
  const customTitle = readCachedSiteTitle()
  document.title = customTitle || i18n.t("meta.pageTitle", { lng: normalized })
}

let initPromise: Promise<void> | null = null

export function initI18n(): Promise<void> {
  if (initPromise) return initPromise
  initPromise = (async () => {
    const initialLng = detectInitialLanguage()
    const initialRes = await importLocaleResource(initialLng)

    await i18n
      .use(LanguageDetector)
      .use(initReactI18next)
      .init({
        lng: initialLng,
        resources: {
          [initialLng]: { translation: initialRes },
        },
        fallbackLng: {
          zh: ["zh-CN"],
          "zh-Hans": ["zh-CN"],
          "zh-SG": ["zh-CN"],
          "zh-TW": ["zh-CN"],
          "zh-HK": ["zh-CN"],
          en: ["en-US"],
          default: [initialLng],
        },
        supportedLngs: [...SUPPORTED_LANGUAGES, "zh", "en"],
        nonExplicitSupportedLngs: true,
        load: "currentOnly",
        detection: {
          order: ["localStorage", "navigator"],
          lookupLocalStorage: "mihob_lang",
          caches: ["localStorage"],
          convertDetectedLanguage: (lng) => normalizeLanguage(lng),
        },
        interpolation: {
          escapeValue: false,
        },
      })

    const origChangeLanguage = i18n.changeLanguage.bind(i18n)
    i18n.changeLanguage = async (lng, callback) => {
      if (lng) {
        await ensureLocaleLoaded(normalizeLanguage(lng))
      }
      return origChangeLanguage(lng, callback)
    }

    syncDocumentMeta(i18n.resolvedLanguage || i18n.language)
    i18n.on("languageChanged", (lng) => {
      syncDocumentMeta(lng)
    })
  })()
  return initPromise
}

export default i18n
