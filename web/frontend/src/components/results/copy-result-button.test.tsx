import { fireEvent, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { renderApp } from '@/test/render'
import { CopyResultButton } from './copy-result-button'

describe('CopyResultButton', () => {
  it('copies once, without also triggering the clickable result around it', () => {
    const onCopy = vi.fn()
    const onResultClick = vi.fn()
    renderApp(<div onClick={onResultClick}><CopyResultButton copied={false} onCopy={onCopy} className="extra" /></div>)

    const button = screen.getByRole('button', { name: 'Copy result' })
    expect(button.className).toContain('extra')
    fireEvent.click(button)
    expect(onCopy).toHaveBeenCalledTimes(1)
    expect(onResultClick).not.toHaveBeenCalled()
  })

  it('acknowledges a finished copy', () => {
    renderApp(<CopyResultButton copied onCopy={() => {}} />)
    expect(screen.getByRole('button').textContent).toBe('Copied')
    expect(screen.getByRole('button').className).not.toContain('undefined')
  })
})
