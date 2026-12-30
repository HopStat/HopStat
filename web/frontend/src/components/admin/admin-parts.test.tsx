import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { AdminPanel } from './admin-panel'
import { HeaderColorPreview } from './header-color-preview'
import { ResourceUsageCell } from './resource-usage-cell'
import { renderApp } from '@/test/render'

describe('AdminPanel', () => {
  it('pads its content unless told otherwise', () => {
    render(<><AdminPanel className="extra">a</AdminPanel><AdminPanel padded={false}>b</AdminPanel></>)
    expect(screen.getByText('a').className).toBe('admin-panel admin-panel--padded extra')
    expect(screen.getByText('b').className).toBe('admin-panel')
  })
})

describe('HeaderColorPreview', () => {
  it.each(['#1e293b', '#ffff00', 'not a colour'])('shows %s with readable text and its contrast', color => {
    renderApp(<HeaderColorPreview color={color} />)
    const ratio = Number(screen.getByText(/:1$/).textContent!.replace(':1', ''))
    expect(ratio).toBeGreaterThanOrEqual(4.5)
  })

  it('uses the chosen colour', () => {
    renderApp(<HeaderColorPreview color="#112233" />)
    expect(screen.getByTitle(/^#112233 · /)).toBeTruthy()
  })
})

describe('ResourceUsageCell', () => {
  const fill = (container: HTMLElement) => container.querySelector<HTMLElement>('.admin-resource-bar__fill')!

  it.each([[42.5, '42.5%'], [120, '100%'], [-1, '0%']])('keeps the bar for %s inside its track', (percent, width) => {
    const { container } = render(<ResourceUsageCell resource={{ percent, level: 'ok' }} level="critical" />)
    expect(fill(container).style.width).toBe(width)
    expect(fill(container).className).toContain('--critical')
    expect(screen.getByText(`${percent.toFixed(1)}%`)).toBeTruthy()
  })

  it('shows a dash when there is no reading', () => {
    const { container } = render(<ResourceUsageCell resource={{ percent: 0, level: 'ok' }} level="ok" available={false} />)
    expect(container.textContent).toBe('—')
  })
})
