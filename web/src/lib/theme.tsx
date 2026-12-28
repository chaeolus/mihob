import { useQuery, useQueryClient } from "@tanstack/react-query"
import {
  createContext,
  type ReactNode,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
} from "react"
import { useTranslation } from "react-i18next"
import { api, queryKeys } from "./api"
import {
  applyThemeToDOM,
  readLocalThemeConfig,
  THEME_CONFIG_STORAGE_KEY,
  writeLocalThemeConfig,
} from "./theme-engine"
import type { CustomTheme, PublicSiteMeta, ThemeConfig } from "./types"

export type Theme = "light" | "dark" | "system"
export type ResolvedThemeMode = "light" | "dark"

interface ThemeContextValue {
  theme: Theme
  resolvedMode: ResolvedThemeMode
  setTheme: (theme: Theme) => void
  activeThemeId: string
  activeTheme: CustomTheme
  customThemes: CustomTheme[]
  setActiveTheme: (themeId: string) => void
  saveCustomTheme: (theme: CustomTheme, activateImmediately: boolean) => void
  deleteCustomTheme: (themeId: string) => void
  siteTitle: string
  siteDescription: string
  updateSiteMeta: (title: string, description: string) => void
}

const DEFAULT_THEME: CustomTheme = {
  id: "default",
  name: "Default (Neutral)",
  light: {},
  dark: {},
}
const SITE_META_CACHE_KEY = "mihob_site_meta_cache"
const STORAGE_KEY = "mihob_theme"

function readCachedSiteMeta(): { title: string; description: string } {
  try {
    const raw = localStorage.getItem(SITE_META_CACHE_KEY)
    if (!raw) return { title: "", description: "" }
    const parsed = JSON.parse(raw) as { title?: string; description?: string }
    return {
      title: typeof parsed.title === "string" ? parsed.title.trim() : "",
      description: typeof parsed.description === "string" ? parsed.description.trim() : "",
    }
  } catch {
    return { title: "", description: "" }
  }
}

function writeCachedSiteMeta(title: string, description: string) {
  try {
    if (!title && !description) {
      localStorage.removeItem(SITE_META_CACHE_KEY)
      return
    }
    localStorage.setItem(SITE_META_CACHE_KEY, JSON.stringify({ title, description }))
  } catch {
    // ignore storage errors
  }
}

const ThemeContext = createContext<ThemeContextValue>({
  theme: "system",
  resolvedMode: "light",
  setTheme: () => {},
  activeThemeId: "default",
  activeTheme: DEFAULT_THEME,
  customThemes: [],
  setActiveTheme: () => {},
  saveCustomTheme: () => false,
  deleteCustomTheme: () => {},
  siteTitle: "",
  siteDescription: "",
  updateSiteMeta: () => {},
})

function resolveMode(mode: Theme): ResolvedThemeMode {
  if (mode === "dark") return "dark"
  if (mode === "light") return "light"
  return window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light"
}

export function ThemeProvider({ children }: { children: ReactNode }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const [theme, setThemeState] = useState<Theme>(() => {
    const saved = localStorage.getItem(STORAGE_KEY) as Theme | null
    return saved === "light" || saved === "dark" || saved === "system" ? saved : "system"
  })
  const [resolvedMode, setResolvedMode] = useState<ResolvedThemeMode>(() => resolveMode(theme))
  const [cachedMeta, setCachedMeta] = useState<{ title: string; description: string }>(() =>
    readCachedSiteMeta()
  )
  const [themeConfig, setThemeConfig] = useState<ThemeConfig>(() => readLocalThemeConfig())
  const [loadedBuiltinTheme, setLoadedBuiltinTheme] = useState<CustomTheme | null>(null)

  const siteMetaQuery = useQuery({
    queryKey: queryKeys.publicSiteMeta,
    queryFn: api.getPublicSiteMeta,
    staleTime: 60_000,
    retry: 1,
  })

  const activeThemeId = themeConfig.active_theme_id || "default"
  const customThemes = themeConfig.custom_themes

  const siteTitle =
    siteMetaQuery.data !== undefined
      ? (siteMetaQuery.data.site_title || "").trim()
      : cachedMeta.title
  const siteDescription =
    siteMetaQuery.data !== undefined
      ? (siteMetaQuery.data.site_description || "").trim()
      : cachedMeta.description

  const matchedCustomTheme = useMemo(
    () => customThemes.find((ct) => ct.id === activeThemeId) ?? null,
    [customThemes, activeThemeId]
  )

  const activeTheme = useMemo<CustomTheme>(() => {
    if (activeThemeId === "default") return DEFAULT_THEME
    if (matchedCustomTheme) return matchedCustomTheme
    if (loadedBuiltinTheme && loadedBuiltinTheme.id === activeThemeId) {
      return loadedBuiltinTheme
    }
    return DEFAULT_THEME
  }, [activeThemeId, matchedCustomTheme, loadedBuiltinTheme])

  // Sync light/dark/system mode
  useEffect(() => {
    const root = document.documentElement
    const apply = (mode: Theme) => {
      const nextResolved = resolveMode(mode)
      root.classList.remove("light", "dark")
      root.classList.add(nextResolved)
      setResolvedMode(nextResolved)
    }

    apply(theme)

    if (theme === "system") {
      const mql = window.matchMedia("(prefers-color-scheme: dark)")
      const onChange = () => apply("system")
      mql.addEventListener("change", onChange)
      return () => mql.removeEventListener("change", onChange)
    }
  }, [theme])

  // Sync theme config across browser tabs
  useEffect(() => {
    const onStorage = (e: StorageEvent) => {
      if (e.key === THEME_CONFIG_STORAGE_KEY) {
        setThemeConfig(readLocalThemeConfig())
      } else if (e.key === STORAGE_KEY) {
        const saved = localStorage.getItem(STORAGE_KEY) as Theme | null
        if (saved === "light" || saved === "dark" || saved === "system") {
          setThemeState(saved)
        }
      }
    }
    window.addEventListener("storage", onStorage)
    return () => window.removeEventListener("storage", onStorage)
  }, [])

  // Apply active theme CSS variables to DOM
  useEffect(() => {
    let cancelled = false
    if (activeThemeId === "default") {
      setLoadedBuiltinTheme(null)
      applyThemeToDOM(null)
      return
    }
    if (matchedCustomTheme) {
      setLoadedBuiltinTheme(null)
      applyThemeToDOM(matchedCustomTheme)
      return
    }
    void import("./theme-presets").then((m) => {
      if (cancelled) return
      const builtin = m.getBuiltinThemeById(activeThemeId)
      if (builtin && !builtin.isDefault) {
        setLoadedBuiltinTheme(builtin)
        applyThemeToDOM(builtin)
      } else {
        setLoadedBuiltinTheme(null)
        applyThemeToDOM(null)
      }
    })
    return () => {
      cancelled = true
    }
  }, [activeThemeId, matchedCustomTheme])

  // Cache public site metadata
  useEffect(() => {
    if (!siteMetaQuery.data) return
    const nextTitle = (siteMetaQuery.data.site_title || "").trim()
    const nextDesc = (siteMetaQuery.data.site_description || "").trim()
    writeCachedSiteMeta(nextTitle, nextDesc)
    setCachedMeta({ title: nextTitle, description: nextDesc })
  }, [siteMetaQuery.data])

  useEffect(() => {
    document.title = siteTitle || t("meta.pageTitle")
    let descEl = document.querySelector('meta[name="description"]')
    if (siteDescription) {
      if (!descEl) {
        descEl = document.createElement("meta")
        descEl.setAttribute("name", "description")
        document.head.appendChild(descEl)
      }
      descEl.setAttribute("content", siteDescription)
    } else if (descEl) {
      descEl.remove()
    }
  }, [siteTitle, siteDescription, t])

  const setTheme = useCallback((next: Theme) => {
    localStorage.setItem(STORAGE_KEY, next)
    setThemeState(next)
  }, [])

  const setActiveTheme = useCallback((themeId: string) => {
    setThemeConfig((prev) =>
      writeLocalThemeConfig({
        ...prev,
        active_theme_id: themeId || "default",
      })
    )
  }, [])

  const saveCustomTheme = useCallback((item: CustomTheme, activateImmediately: boolean): void => {
    setThemeConfig((prev) => {
      const existed = prev.custom_themes.some((ct) => ct.id === item.id)
      const nextList = existed
        ? prev.custom_themes.map((ct) => (ct.id === item.id ? item : ct))
        : [...prev.custom_themes, item]
      const nextActiveId = activateImmediately ? item.id : prev.active_theme_id
      return writeLocalThemeConfig({
        active_theme_id: nextActiveId,
        custom_themes: nextList,
      })
    })
  }, [])

  const deleteCustomTheme = useCallback((themeId: string) => {
    setThemeConfig((prev) => {
      const nextList = prev.custom_themes.filter((ct) => ct.id !== themeId)
      const nextActiveId = prev.active_theme_id === themeId ? "default" : prev.active_theme_id
      return writeLocalThemeConfig({
        active_theme_id: nextActiveId,
        custom_themes: nextList,
      })
    })
  }, [])

  const updateSiteMeta = useCallback(
    (title: string, description: string) => {
      const cleanTitle = title.trim()
      const cleanDesc = description.trim()
      writeCachedSiteMeta(cleanTitle, cleanDesc)
      setCachedMeta({ title: cleanTitle, description: cleanDesc })
      qc.setQueryData<PublicSiteMeta>(queryKeys.publicSiteMeta, {
        site_title: cleanTitle,
        site_description: cleanDesc,
      })
    },
    [qc]
  )

  const value = useMemo<ThemeContextValue>(
    () => ({
      theme,
      resolvedMode,
      setTheme,
      activeThemeId,
      activeTheme,
      customThemes,
      setActiveTheme,
      saveCustomTheme,
      deleteCustomTheme,
      siteTitle,
      siteDescription,
      updateSiteMeta,
    }),
    [
      theme,
      resolvedMode,
      setTheme,
      activeThemeId,
      activeTheme,
      customThemes,
      setActiveTheme,
      saveCustomTheme,
      deleteCustomTheme,
      siteTitle,
      siteDescription,
      updateSiteMeta,
    ]
  )

  return <ThemeContext.Provider value={value}>{children}</ThemeContext.Provider>
}

export function useTheme() {
  return useContext(ThemeContext)
}
