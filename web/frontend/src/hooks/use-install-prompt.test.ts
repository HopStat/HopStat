import { act, renderHook } from '@testing-library/react'
import { createElement } from 'react'
import { renderToString } from 'react-dom/server'
import { describe, expect, it, vi } from 'vitest'
import { initInstallPrompt } from '@/lib/install-prompt'
import { useInstallPrompt } from './use-install-prompt'

describe('useInstallPrompt', () => {
  it('offers the install once the browser allows it and withdraws it after use', async () => {
    initInstallPrompt()
    const { result } = renderHook(() => useInstallPrompt())
    expect(result.current.mode).toBe('none')

    const prompt = vi.fn().mockResolvedValue(undefined)
    act(() => {
      window.dispatchEvent(Object.assign(new Event('beforeinstallprompt'), {
        prompt,
        userChoice: Promise.resolve({ outcome: 'dismissed' as const }),
      }))
    })
    expect(result.current.mode).toBe('prompt')

    await act(async () => { await expect(result.current.prompt()).resolves.toBe(false) })
    expect(prompt).toHaveBeenCalledOnce()
    expect(result.current.mode).toBe('none')
  })

  it('offers nothing when rendered without a browser', () => {
    const Probe = () => createElement('span', null, useInstallPrompt().mode)
    expect(renderToString(createElement(Probe))).toBe('<span>none</span>')
  })
})
