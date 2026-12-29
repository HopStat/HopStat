import { act, fireEvent, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderApp } from '@/test/render'
import { ResultShareBar } from './result-share-bar'

const URL = 'https://lg.example/ping/8.8.8.8'
const writeText = vi.fn<(text: string) => Promise<void>>()

beforeEach(() => {
  vi.useFakeTimers()
  writeText.mockReset().mockResolvedValue()
  Object.assign(navigator, { clipboard: { writeText } })
})

const clickCopy = () => act(async () => { fireEvent.click(screen.getByRole('button')) })
const advance = (ms: number) => act(() => { vi.advanceTimersByTime(ms) })

describe('ResultShareBar', () => {
  it('names the query it shares', () => {
    const { container } = renderApp(<ResultShareBar command="Ping" target="8.8.8.8" nodeName="BURSA" shareUrl={URL} />)
    for (const text of ['Ping', '8.8.8.8', 'BURSA']) expect(screen.getByText(text)).toBeTruthy()
    expect(container.querySelector('.result-share-bar__node')).toBeTruthy()
  })

  it('leaves the node out when it is not known', () => {
    const { container } = renderApp(<ResultShareBar command="Ping" target="8.8.8.8" shareUrl={URL} />)
    expect(container.querySelector('.result-share-bar__node')).toBeNull()
  })

  it('copies the link and acknowledges it for two seconds', async () => {
    renderApp(<ResultShareBar command="Ping" target="8.8.8.8" shareUrl={URL} />)
    await clickCopy()
    expect(writeText).toHaveBeenCalledWith(URL)
    expect(screen.getByRole('button').textContent).toBe('Link copied')
    advance(2000)
    expect(screen.getByRole('button').textContent).toBe('Copy link')
  })

  it('keeps the acknowledgement for the full time after a second copy', async () => {
    renderApp(<ResultShareBar command="Ping" target="8.8.8.8" shareUrl={URL} />)
    await clickCopy()
    advance(1500)
    await clickCopy()
    advance(1000)
    expect(screen.getByRole('button').textContent).toBe('Link copied')
    advance(1000)
    expect(screen.getByRole('button').textContent).toBe('Copy link')
  })

  it('does not claim success when the copy failed', async () => {
    writeText.mockRejectedValue(new Error('denied'))
    renderApp(<ResultShareBar command="Ping" target="8.8.8.8" shareUrl={URL} />)
    await clickCopy()
    expect(screen.getByRole('button').textContent).toBe('Copy link')
  })
})
