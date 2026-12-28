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
import { api, getStoredToken, queryKeys, setStoredToken } from "./api"
import type { Admin } from "./types"

interface AuthContextValue {
  token: string | null
  admin: Admin | null
  isLoading: boolean
  loginSuccess: (token: string, admin: Admin) => void
  logout: () => void
}

const AuthContext = createContext<AuthContextValue>({
  token: null,
  admin: null,
  isLoading: true,
  loginSuccess: () => {},
  logout: () => {},
})

export function AuthProvider({ children }: { children: ReactNode }) {
  const [token, setToken] = useState<string | null>(() => getStoredToken())
  const qc = useQueryClient()

  useEffect(() => {
    const onUnauth = () => {
      setToken(null)
      qc.clear()
    }
    window.addEventListener("mihob:unauthorized", onUnauth)
    return () => window.removeEventListener("mihob:unauthorized", onUnauth)
  }, [qc])

  const meQuery = useQuery({
    queryKey: queryKeys.me,
    queryFn: api.me,
    enabled: Boolean(token),
    retry: false,
  })

  const loginSuccess = useCallback(
    (nextToken: string, admin: Admin) => {
      setStoredToken(nextToken)
      setToken(nextToken)
      qc.setQueryData(queryKeys.me, admin)
    },
    [qc]
  )

  const logout = useCallback(() => {
    setStoredToken(null)
    setToken(null)
    qc.clear()
  }, [qc])

  const isLoading = Boolean(token) && meQuery.isLoading
  const admin = meQuery.data ?? null
  const value = useMemo<AuthContextValue>(
    () => ({ token, admin, isLoading, loginSuccess, logout }),
    [token, admin, isLoading, loginSuccess, logout]
  )

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>
}

export function useAuth() {
  return useContext(AuthContext)
}
