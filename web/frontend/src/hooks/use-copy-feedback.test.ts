import { afterEach, describe, expect, it, vi } from 'vitest'
import { act, renderHook } from '@testing-library/react'
import { useCopyFeedback } from './use-copy-feedback'

function setClipboard(value: unknown) {
  Object.defineProperty(navigator, 'clipboard', { value, configurable: true })
}

function setExecCommand(value: unknown) {
  Object.defineProperty(document, 'execCommand', { value, configurable: true, writable: true })
}

afterEach(() => {
  setClipboard(undefined)
  setExecCommand(undefined)
})

describe('useCopyFeedback', () => {
  it('copies through the fallback when navigator.clipboard is missing', async () => {
    setClipboard(undefined)
    const exec = vi.fn(() => true)
    setExecCommand(exec)
    const { result } = renderHook(() => useCopyFeedback(() => 'report'))

    await act(async () => { result.current.copy() })

    expect(exec).toHaveBeenCalledWith('copy')
    expect(result.current.copied).toBe(true)
  })

  it('does not acknowledge a failed copy', async () => {
    setClipboard(undefined)
    setExecCommand(undefined)
    const { result } = renderHook(() => useCopyFeedback(() => 'report'))

    await act(async () => { result.current.copy() })

    expect(result.current.copied).toBe(false)
  })
})
