import { screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { renderApp } from '@/test/render'
import { ResultPing } from './result-ping'

const card = (label: string) => screen.getByText(label).nextElementSibling as HTMLElement
const values = () =>
  ['Sent', 'Received', 'Loss', 'Min RTT', 'Avg RTT', 'Max RTT'].map(label => card(label).textContent)

describe('ResultPing', () => {
  it('shows the finished statistics', () => {
    renderApp(<ResultPing result={{ packets_sent: 4, packets_recv: 4, packet_loss: 0, min_rtt: 0.5, avg_rtt: 1.25, max_rtt: 2 }} />)
    expect(values()).toEqual(['4', '4', '0.0%', '500.0µs', '1.25ms', '2.00ms'])
  })

  it.each([
    [0, 'text-success-on-surface'],
    [5, 'text-warning-on-surface'],
    [25, 'text-destructive-on-surface'],
  ])('colours a loss of %d%% as %s', (loss, className) => {
    renderApp(<ResultPing result={{ packets_sent: 4, packets_recv: 1, packet_loss: loss }} />)
    expect(card('Loss').className).toContain(className)
  })

  it('shows placeholders rather than zeros while nothing has arrived', () => {
    renderApp(<ResultPing result={{}} running />)
    expect(values()).toEqual(['…', '…', '…', '…', '…', '…'])
  })

  it('counts up while running but holds the loss back until the end', () => {
    renderApp(<ResultPing result={{ packets_sent: 2, packets_recv: 2, packet_loss: 0, min_rtt: 1, avg_rtt: 1, max_rtt: 1 }} running />)
    expect(values()).toEqual(['2', '2', '…', '1.00ms', '1.00ms', '1.00ms'])
    expect(card('Loss').className).not.toContain('text-success')
  })

  it('shows dashes, never NaN, when a finished ping has no usable numbers', () => {
    renderApp(<ResultPing result={{ packets_sent: NaN, packet_loss: NaN, min_rtt: 3 }} />)
    expect(values()).toEqual(['—', '—', '—', '—', '—', '—'])
    expect(card('Loss').className).not.toMatch(/on-surface/)
  })

  it('has no round-trip times when every packet was lost', () => {
    renderApp(<ResultPing result={{ packets_sent: 4, packets_recv: 0, packet_loss: 100, min_rtt: 0, avg_rtt: 0, max_rtt: 0 }} />)
    expect(values()).toEqual(['4', '0', '100.0%', '—', '—', '—'])
  })
})
