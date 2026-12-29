import { fireEvent, screen } from '@testing-library/react'
import type { ComponentProps } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { WhatsNewDialog } from './whats-new-dialog'
import { tr } from '@/test/admin-form'
import { renderApp } from '@/test/render'

function setup(props: Partial<ComponentProps<typeof WhatsNewDialog>> = {}) {
  const spies = { onOpenChange: vi.fn(), onDismiss: vi.fn(), onUpdate: vi.fn() }
  renderApp(<WhatsNewDialog open version="v2.0.0" {...spies} {...props} />)
  return spies
}
const escape = () => fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' })
const button = (name: string) => screen.getByRole('button', { name })

describe('WhatsNewDialog', () => {
  it('shows the step between versions, the notes and the release link', () => {
    setup({ currentVersion: '1.0.0', releaseNotes: 'Faster maps', releaseVersions: ['v1.1.0', 'v2.0.0'], releaseUrl: 'https://example.com/r' })
    expect(screen.getByText('v1.0.0')).toBeTruthy()
    expect(screen.getByText('v2.0.0')).toBeTruthy()
    expect(screen.getByText('Faster maps')).toBeTruthy()
    expect(screen.getByText('2 releases included')).toBeTruthy()
    expect(screen.getByRole('link').getAttribute('href')).toBe('https://example.com/r')
  })

  it.each([
    [{ currentVersion: '2.0.0' }],
    [{ version: '' }],
  ])('leaves out what it does not have', props => {
    setup({ ...props, releaseNotes: ' ' })
    expect(document.querySelector('.admin-version-card__path')).toBeNull()
    expect(screen.getByText(tr('admin.whats_new_empty'))).toBeTruthy()
    expect(screen.queryByRole('link')).toBeNull()
  })

  it('dismisses once, by button or Escape', () => {
    const { onDismiss, onOpenChange } = setup()
    fireEvent.click(button(tr('admin.whats_new_got_it')))
    expect(onDismiss).toHaveBeenCalledTimes(1)
    expect(onOpenChange).toHaveBeenLastCalledWith(false)
    escape()
    expect(onDismiss).toHaveBeenCalledTimes(2)
  })

  it('offers the update only when this server can install it', () => {
    const { onUpdate } = setup({ updateAvailable: true, selfUpdateEnabled: true })
    fireEvent.click(button(tr('admin.update_apply')))
    expect(onUpdate).toHaveBeenCalledTimes(1)
  })

  it('shows only the dismiss button when self-update is off', () => {
    setup({ updateAvailable: true, selfUpdateEnabled: false })
    expect(screen.queryByRole('button', { name: tr('admin.update_apply') })).toBeNull()
    expect(button(tr('admin.whats_new_got_it'))).toBeTruthy()
  })

  it('cannot be closed while an update runs', () => {
    const { onDismiss, onOpenChange } = setup({ updateAvailable: true, selfUpdateEnabled: true, confirming: true })
    expect(button(tr('admin.update_applying'))).toHaveProperty('disabled', true)
    escape()
    expect(onDismiss).not.toHaveBeenCalled()
    expect(onOpenChange).not.toHaveBeenCalled()
  })

  it('shows why an update failed', () => {
    setup({ updateError: 'Update failed' })
    expect(screen.getByRole('alert').textContent).toBe('Update failed')
  })
})
