import { useEffect, useState } from 'react'
import { api } from '@/lib/api-client'
import type { MyIPResult } from '@/types/domain'

/** The visitor's own address, or null until it is known (or when it cannot be read). */
export function useMyIP(): MyIPResult | null {
  const [info, setInfo] = useState<MyIPResult | null>(null)
  useEffect(() => {
    api.get<MyIPResult>('/myip').then(setInfo).catch(() => {})
  }, [])
  return info
}
