import { afterEach, describe, expect, it, vi } from 'vitest'
import { act, renderHook } from '@testing-library/react'
import { isTextSelectionClick, useCopyFeedback } from './use-copy-feedback'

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

describe('copy acknowledgement timing', () => {
  it('restarts the two seconds when copying again', async () => {
    vi.useFakeTimers()
    setExecCommand(() => true)
    const { result } = renderHook(() => useCopyFeedback(() => 'report'))

    await act(async () => { result.current.copy() })
    act(() => { vi.advanceTimersByTime(1500) })
    await act(async () => { result.current.copy() })
    act(() => { vi.advanceTimersByTime(1500) })
    expect(result.current.copied).toBe(true)

    act(() => { vi.advanceTimersByTime(500) })
    expect(result.current.copied).toBe(false)
  })
})

describe('isTextSelectionClick', () => {
  it('tells a finished text selection from a plain click', () => {
    const selection = vi.spyOn(window, 'getSelection')
    selection.mockReturnValue({ toString: () => ' 8.8.8.8 ' } as Selection)
    expect(isTextSelectionClick()).toBe(true)
    selection.mockReturnValue({ toString: () => ' ' } as Selection)
    expect(isTextSelectionClick()).toBe(false)
    selection.mockReturnValue(null)
    expect(isTextSelectionClick()).toBe(false)
  })
})
