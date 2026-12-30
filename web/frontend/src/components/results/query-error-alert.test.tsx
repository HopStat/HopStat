import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { QueryErrorAlert } from './query-error-alert'

describe('QueryErrorAlert', () => {
  it('announces the message', () => {
    render(<QueryErrorAlert message="Command timed out." className="mb-2" />)
    const alert = screen.getByRole('alert')
    expect(alert.textContent).toBe('Command timed out.')
    expect(alert.className).toContain('mb-2')
  })

  it('renders nothing for a blank message', () => {
    const { container } = render(<QueryErrorAlert message="  " />)
    expect(container.innerHTML).toBe('')
  })
})
