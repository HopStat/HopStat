import { act, fireEvent, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderApp } from '@/test/render'
import { OutputTerminal } from './output-terminal'

const writeText = vi.fn<(text: string) => Promise<void>>()

beforeEach(() => {
  vi.useFakeTimers()
  writeText.mockReset().mockResolvedValue()
  Object.assign(navigator, { clipboard: { writeText } })
})

const clickCopy = () => act(async () => { fireEvent.click(screen.getByRole('button')) })
const advance = (ms: number) => act(() => { vi.advanceTimersByTime(ms) })

describe('OutputTerminal', () => {
  it('has nothing to copy until output arrives', () => {
    const { container } = renderApp(<OutputTerminal lines={[]} isRunning />)
    expect(screen.queryByRole('button')).toBeNull()
    expect(container.querySelector('[aria-busy="true"]')).toBeTruthy()
  })

  it('prints lines in order and reports completion', () => {
    const { container } = renderApp(<OutputTerminal lines={['one', 'two']} />)
    expect([...container.querySelectorAll('.output-terminal__line')].map(l => l.textContent)).toEqual(['one', 'two'])
    expect(screen.getByText('Completed')).toBeTruthy()
    expect(container.querySelector('[aria-busy]')).toBeNull()
  })

  it('marks AS numbers without altering the text', () => {
    const line = ' 1  10.0.0.1 [AS15169 GOOGLE]  1 ms [AS3356]'
    const { container } = renderApp(<OutputTerminal lines={[line]} />)
    expect(container.querySelector('.output-terminal__line')?.textContent).toBe(line)
    expect([...container.querySelectorAll('.output-terminal__asn')].map(l => l.textContent))
      .toEqual(['[AS15169 GOOGLE]', '[AS3356]'])
  })

  it('animates only hop lines, and only when asked', () => {
    const lines = ['traceroute to 8.8.8.8', '1 10.0.0.1 1 ms', '2 8.8.8.8 [AS15169] 2 ms']
    const { container, unmount } = renderApp(<OutputTerminal lines={lines} animateHops />)
    expect([...container.querySelectorAll('.output-terminal__line')].map(l => l.classList.contains('animate-hop-in')))
      .toEqual([false, true, true])
    unmount()

    const plain = renderApp(<OutputTerminal lines={lines} />)
    expect(plain.container.querySelector('.animate-hop-in')).toBeNull()
  })

  it('follows the newest line', () => {
    vi.spyOn(Element.prototype, 'scrollHeight', 'get').mockReturnValue(640)
    const { container } = renderApp(<OutputTerminal lines={['one']} isRunning />)
    expect(container.querySelector('.output-terminal__body')?.scrollTop).toBe(640)
  })

  it('copies the bare lines, or the full report when one is given', async () => {
    const { unmount } = renderApp(<OutputTerminal lines={['one', 'two']} />)
    await clickCopy()
    expect(writeText).toHaveBeenLastCalledWith('one\ntwo')
    unmount()

    renderApp(<OutputTerminal lines={['one']} copyText={() => 'report'} />)
    await clickCopy()
    expect(writeText).toHaveBeenLastCalledWith('report')
  })

  it('keeps the acknowledgement for two seconds after the latest copy', async () => {
    renderApp(<OutputTerminal lines={['one']} />)
    await clickCopy()
    expect(screen.getByRole('button').textContent).toBe('Copied')
    advance(1500)
    await clickCopy()
    advance(1000)
    expect(screen.getByRole('button').textContent).toBe('Copied')
    advance(1000)
    expect(screen.getByRole('button').textContent).toBe('Copy')
  })

  it('does not claim success when the copy failed', async () => {
    writeText.mockRejectedValue(new Error('denied'))
    renderApp(<OutputTerminal lines={['one']} />)
    await clickCopy()
    expect(screen.getByRole('button').textContent).toBe('Copy')
  })
})
