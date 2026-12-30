import { act, fireEvent, screen, waitFor } from '@testing-library/react'
import { useLocation } from 'react-router-dom'
import { describe, expect, it, vi } from 'vitest'
import { LoginPage } from './login-page'
import { ApiError } from '@/lib/api-client'
import { deferred, field, tr, type } from '@/test/admin-form'
import { renderApp } from '@/test/render'

type Options = NonNullable<Parameters<typeof renderApp>[1]>

function Path() {
  return <output>{useLocation().pathname}</output>
}

function renderLogin(auth: Options['auth'] = {}, settings: Options['settings'] = {}) {
  return renderApp(<><LoginPage /><Path /></>, { route: '/admin/login', auth: { isAuthenticated: false, ...auth }, settings })
}

const path = () => screen.getByRole('status').textContent
const submitButton = () => screen.getByRole('button', { name: tr('login.submit') })

function submit() {
  type(field(tr('login.email')), 'admin@example.com')
  type(field(tr('login.password')), 'hunter22')
  fireEvent.click(submitButton())
}

describe('LoginPage', () => {
  it('signs in and opens the admin area', async () => {
    const pending = deferred<void>()
    const login = vi.fn(() => pending.promise)
    renderLogin({ login })
    submit()
    expect(login).toHaveBeenCalledWith('admin@example.com', 'hunter22')
    expect(submitButton()).toHaveProperty('disabled', true)
    expect(path()).toBe('/admin/login')
    await act(async () => { pending.resolve() })
    expect(path()).toBe('/admin')
  })

  it('shows why a login failed and clears it on the next attempt', async () => {
    const login = vi.fn<(email: string, password: string) => Promise<void>>()
      .mockRejectedValueOnce(new ApiError('too many attempts'))
      .mockRejectedValueOnce(new Error('network down'))
      .mockRejectedValueOnce('odd')
      .mockReturnValueOnce(new Promise(() => {}))
    renderLogin({ login })
    submit()
    expect((await screen.findByRole('alert')).textContent).toBe('too many attempts')
    expect(path()).toBe('/admin/login')
    expect(submitButton()).toHaveProperty('disabled', false)
    submit()
    await waitFor(() => expect(screen.getByRole('alert').textContent).toBe('network down'))
    submit()
    await waitFor(() => expect(screen.getByRole('alert').textContent).not.toBe('network down'))
    expect(screen.getByRole('alert').textContent).not.toBe('')
    submit()
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('skips the form when already signed in', () => {
    renderLogin({ isAuthenticated: true, ready: true })
    expect(path()).toBe('/admin')
  })

  it('stays on the form while the session is still being checked', () => {
    renderLogin({ isAuthenticated: true, ready: false })
    expect(path()).toBe('/admin/login')
  })

  it('shows the configured brand', () => {
    renderLogin({}, { site_name: 'Example LG', logo_path: '/logo.png?v=1', header_color: '#ff0000' })
    expect(screen.getByRole('img', { name: 'Example LG' }).getAttribute('src')).toBe('/logo.png?v=1')
  })

  it('falls back to the default brand', () => {
    renderLogin({}, { site_name: '', logo_path: '', header_color: '' })
    expect(screen.getByText('HopStat')).toBeTruthy()
    expect(screen.queryByRole('img')).toBeNull()
  })

  it('switches the theme', () => {
    const { container } = renderLogin()
    const toggle = container.querySelector<HTMLButtonElement>('.admin-login-toolbar button')!
    const before = document.documentElement.classList.contains('dark')
    const icon = toggle.innerHTML
    fireEvent.click(toggle)
    expect(document.documentElement.classList.contains('dark')).toBe(!before)
    expect(toggle.innerHTML).not.toBe(icon)
  })
})
