import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { loadAdmin } from './load-admin'

const reload = vi.fn()
beforeEach(() => {
  reload.mockReset()
  vi.stubGlobal('location', { reload })
})
afterEach(() => {
  sessionStorage.clear()
  vi.unstubAllGlobals()
})

describe('loadAdmin', () => {
  it('loads the admin pages', async () => {
    expect((await loadAdmin()).LoginPage).toBeTypeOf('function')
  })

  it('reloads once when the bundle is gone, then reports the error', async () => {
    const gone = () => Promise.reject(new Error('gone'))
    void loadAdmin(gone)
    await vi.waitFor(() => expect(reload).toHaveBeenCalledTimes(1))
    await expect(loadAdmin(gone)).rejects.toThrow('gone')
    expect(reload).toHaveBeenCalledTimes(1)
  })

  it('may reload again after a load that worked', async () => {
    const gone = () => Promise.reject(new Error('gone'))
    void loadAdmin(gone)
    await vi.waitFor(() => expect(reload).toHaveBeenCalledTimes(1))
    await loadAdmin()
    void loadAdmin(gone)
    await vi.waitFor(() => expect(reload).toHaveBeenCalledTimes(2))
  })
})
