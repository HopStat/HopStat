import { afterEach, describe, expect, it, vi } from 'vitest'
import { copyToClipboard } from './clipboard'

function setClipboard(value: unknown) {
  Object.defineProperty(navigator, 'clipboard', { value, configurable: true })
}

function setExecCommand(value: unknown) {
  Object.defineProperty(document, 'execCommand', { value, configurable: true, writable: true })
}

afterEach(() => {
  setClipboard(undefined)
  setExecCommand(undefined)
  document.body.innerHTML = ''
})

describe('copyToClipboard', () => {
  it('uses the async clipboard when available', async () => {
    const writeText = vi.fn(() => Promise.resolve())
    setClipboard({ writeText })
    await expect(copyToClipboard('hello')).resolves.toBe(true)
    expect(writeText).toHaveBeenCalledWith('hello')
  })

  it('falls back to a selection copy without navigator.clipboard', async () => {
    setClipboard(undefined)
    const button = document.createElement('button')
    document.body.appendChild(button)
    button.focus()
    let copied = ''
    setExecCommand(vi.fn(() => {
      copied = (document.activeElement as HTMLTextAreaElement).value
      return true
    }))

    await expect(copyToClipboard('fallback')).resolves.toBe(true)
    expect(copied).toBe('fallback')
    expect(document.querySelector('textarea')).toBeNull()
    expect(document.activeElement).toBe(button)
  })

  it('falls back when the async clipboard rejects', async () => {
    setClipboard({ writeText: vi.fn(() => Promise.reject(new Error('denied'))) })
    const exec = vi.fn(() => true)
    setExecCommand(exec)
    await expect(copyToClipboard('x')).resolves.toBe(true)
    expect(exec).toHaveBeenCalledWith('copy')
  })

  it('copies when nothing had focus', async () => {
    vi.spyOn(document, 'activeElement', 'get').mockReturnValue(null)
    setExecCommand(() => true)
    await expect(copyToClipboard('x')).resolves.toBe(true)
  })

  it('reports failure when neither method works', async () => {
    setClipboard(undefined)
    setExecCommand(undefined)
    await expect(copyToClipboard('x')).resolves.toBe(false)

    setExecCommand(() => { throw new Error('blocked') })
    await expect(copyToClipboard('x')).resolves.toBe(false)
    expect(document.querySelector('textarea')).toBeNull()
  })
})
