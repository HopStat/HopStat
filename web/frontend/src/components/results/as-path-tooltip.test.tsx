import { fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { AsPathTooltip } from './as-path-tooltip'

beforeEach(() => {
  vi.spyOn(Element.prototype, 'getBoundingClientRect').mockReturnValue(new DOMRect(100, 50, 40, 20))
})

const anchor = () => screen.getByText('AS1')

describe('AsPathTooltip', () => {
  it('opens centred above the hop and closes when the pointer leaves', () => {
    render(<AsPathTooltip lines={['Google LLC - United States']} className="extra">AS1</AsPathTooltip>)
    expect(screen.queryByRole('tooltip')).toBeNull()

    fireEvent.mouseEnter(anchor())
    const tip = screen.getByRole('tooltip')
    expect(tip.textContent).toBe('Google LLC - United States')
    expect([tip.style.left, tip.style.top]).toEqual(['120px', '42px'])
    expect(tip.className).toContain('-translate-y-full')
    // Outside the scrolling table, which would clip it.
    expect(tip.parentElement).toBe(document.body)

    fireEvent.mouseLeave(anchor())
    expect(screen.queryByRole('tooltip')).toBeNull()
  })

  it('opens below the hop on request, and follows focus too', () => {
    render(<AsPathTooltip lines={['Google']} placement="bottom">AS1</AsPathTooltip>)
    fireEvent.focus(anchor())
    const tip = screen.getByRole('tooltip')
    expect(tip.style.top).toBe('78px')
    expect(anchor().tabIndex).toBe(0)
    expect(anchor().getAttribute('aria-describedby')).toBe(tip.id)
    expect(tip.className).not.toContain('-translate-y-full')
    fireEvent.blur(anchor())
    expect(screen.queryByRole('tooltip')).toBeNull()
  })

  it('has no tooltip when nothing is known about the hop', () => {
    render(<AsPathTooltip lines={[]} className="extra">AS1</AsPathTooltip>)
    fireEvent.mouseEnter(anchor())
    expect(screen.queryByRole('tooltip')).toBeNull()
    expect(anchor().className).toBe('extra')
  })
})
