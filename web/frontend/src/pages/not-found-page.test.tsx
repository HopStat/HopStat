import { expect, it } from 'vitest'
import { act, screen } from '@testing-library/react'
import { NotFoundPage } from './not-found-page'
import { renderApp } from '@/test/render'

it('says the page is missing and links home', async () => {
  renderApp(<NotFoundPage />)
  await act(async () => {})
  expect(screen.getByText('Page not found')).toBeTruthy()
  expect(screen.getByRole('link', { name: 'Go Home' }).getAttribute('href')).toBe('/')
})
