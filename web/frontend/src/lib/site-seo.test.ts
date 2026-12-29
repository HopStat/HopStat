import { afterEach, describe, expect, it } from 'vitest'
import { absoluteAssetUrl, upsertJsonLd, upsertLink, upsertMeta } from './site-seo'

afterEach(() => { document.head.innerHTML = '' })

const all = (selector: string) => [...document.head.querySelectorAll(selector)]

describe('absoluteAssetUrl', () => {
  it('makes local paths absolute and leaves full URLs alone', () => {
    expect(absoluteAssetUrl('')).toBe('')
    expect(absoluteAssetUrl('HTTPS://cdn.example/a.png')).toBe('HTTPS://cdn.example/a.png')
    expect(absoluteAssetUrl('/a.png')).toBe(`${window.location.origin}/a.png`)
    expect(absoluteAssetUrl('a.png')).toBe(`${window.location.origin}/a.png`)
  })
})

describe('upsertMeta', () => {
  it('creates a tag once, then updates it', () => {
    upsertMeta('property', 'og:title', ' One ')
    upsertMeta('property', 'og:title', 'Two')
    expect(all('meta').map(el => el.outerHTML)).toEqual(['<meta property="og:title" content="Two">'])
  })

  it('drops the tag when its value is cleared', () => {
    upsertMeta('name', 'description', 'Old')
    upsertMeta('name', 'description', '  ')
    expect(all('meta')).toHaveLength(0)
  })
})

describe('upsertLink', () => {
  it('creates a link once, then updates it', () => {
    upsertLink('canonical', ' https://a.example/ ')
    upsertLink('canonical', 'https://b.example/')
    upsertLink('canonical')
    expect(all('link').map(el => el.getAttribute('href'))).toEqual(['https://b.example/'])
  })

  it('keeps one link per size', () => {
    upsertLink('icon', '/16.png', { sizes: '16x16', type: 'image/png' })
    upsertLink('icon', '/32.png', { sizes: '32x32' })
    upsertLink('icon', '/16b.png', { sizes: '16x16' })
    expect(all('link').map(el => [el.getAttribute('sizes'), el.getAttribute('type'), el.getAttribute('href')])).toEqual([
      ['16x16', 'image/png', '/16b.png'],
      ['32x32', null, '/32.png'],
    ])
  })
})

describe('upsertJsonLd', () => {
  it('creates, updates and removes the script', () => {
    upsertJsonLd('ld', null)
    upsertJsonLd('ld', { a: 1 })
    upsertJsonLd('ld', { a: 2 })
    expect(all('script').map(el => [el.getAttribute('type'), el.textContent])).toEqual([['application/ld+json', '{"a":2}']])
    upsertJsonLd('ld', null)
    expect(all('script')).toEqual([])
  })
})
