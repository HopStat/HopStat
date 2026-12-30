import { expect, it } from 'vitest'
import { act } from '@testing-library/react'
import { BrandStyleInjector } from './brand-style-injector'
import { readAppearanceCache } from '@/lib/appearance-cache'
import { useTheme } from '@/contexts/theme-context'
import { renderApp } from '@/test/render'

function ThemeButton() {
  const { toggleTheme } = useTheme()
  return <button onClick={toggleTheme}>theme</button>
}

it('stores the appearance for the next visit and again when the theme changes', async () => {
  const { getByText } = renderApp(<><BrandStyleInjector /><ThemeButton /></>, {
    settings: { header_color: '#336699', site_name: 'Example LG', site_description: 'Diagnostics' },
  })
  await act(async () => {})
  expect(readAppearanceCache()).toMatchObject({
    header_color: '#336699', site_name: 'Example LG', site_description: 'Diagnostics', theme: 'light',
  })
  act(() => getByText('theme').click())
  expect(readAppearanceCache()).toMatchObject({ header_color: '#336699', theme: 'dark' })
})
