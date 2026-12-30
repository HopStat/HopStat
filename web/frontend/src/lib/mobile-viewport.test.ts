import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  blurActiveFieldPreservingScroll,
  enhanceViewportForVirtualKeyboard,
  isMobileQueryLayout,
  scrollResultsBelowSticky,
} from './mobile-viewport'

const media = (matches: boolean) =>
  vi.spyOn(window, 'matchMedia').mockImplementation(query => ({ matches, media: query }) as MediaQueryList)

afterEach(() => {
  document.head.innerHTML = ''
  document.body.innerHTML = ''
  document.documentElement.removeAttribute('style')
})

describe('isMobileQueryLayout', () => {
  it('follows the phone breakpoint', () => {
    const spy = media(true)
    expect(isMobileQueryLayout()).toBe(true)
    expect(spy).toHaveBeenCalledWith('(max-width: 639px)')
    media(false)
    expect(isMobileQueryLayout()).toBe(false)
  })

  it('is false without a window', () => {
    vi.stubGlobal('window', undefined)
    expect(isMobileQueryLayout()).toBe(false)
  })
})

describe('enhanceViewportForVirtualKeyboard', () => {
  const content = () => document.querySelector('meta')?.getAttribute('content')
  beforeEach(() => { vi.stubGlobal('navigator', { virtualKeyboard: {} }) })

  it('extends the viewport once where the keyboard API exists', () => {
    document.head.innerHTML = '<meta name="viewport" content="width=device-width">'
    enhanceViewportForVirtualKeyboard()
    enhanceViewportForVirtualKeyboard()
    expect(content()).toBe('width=device-width, interactive-widget=overlays-content')
  })

  it.each([undefined, {}])('leaves the viewport alone when navigator is %j', nav => {
    vi.stubGlobal('navigator', nav)
    document.head.innerHTML = '<meta name="viewport" content="width=device-width">'
    enhanceViewportForVirtualKeyboard()
    expect(content()).toBe('width=device-width')
  })

  it('copes with a missing or empty viewport tag', () => {
    enhanceViewportForVirtualKeyboard()
    expect(document.querySelector('meta')).toBeNull()
    document.head.innerHTML = '<meta name="viewport">'
    enhanceViewportForVirtualKeyboard()
    expect(content()).toContain('interactive-widget=overlays-content')
  })
})

describe('blurActiveFieldPreservingScroll', () => {
  it('drops focus from the active field', () => {
    const input = document.body.appendChild(document.createElement('input'))
    input.focus()
    expect(document.activeElement).toBe(input)
    blurActiveFieldPreservingScroll()
    expect(document.activeElement).toBe(document.body)
  })

  it('does nothing when no element has focus', () => {
    vi.spyOn(document, 'activeElement', 'get').mockReturnValue(null)
    expect(() => blurActiveFieldPreservingScroll()).not.toThrow()
  })
})

describe('scrollResultsBelowSticky', () => {
  const element = (top: number, height = 0) => {
    const el = document.createElement('div')
    el.getBoundingClientRect = () => ({ top }) as DOMRect
    Object.defineProperty(el, 'offsetHeight', { value: height })
    return el
  }
  const scrollTo = vi.fn()
  beforeEach(() => {
    scrollTo.mockClear()
    vi.stubGlobal('scrollTo', scrollTo)
    vi.stubGlobal('scrollY', 100)
  })

  it('puts the results just under the sticky form', () => {
    media(true)
    scrollResultsBelowSticky(element(0, 60), element(400))
    expect(scrollTo).toHaveBeenCalledWith({ top: 432, left: 0, behavior: 'auto' })
    expect(document.documentElement.style.getPropertyValue('--query-sticky-offset')).toBe('68px')
  })

  it('never scrolls above the page', () => {
    media(true)
    scrollResultsBelowSticky(null, element(-200))
    expect(scrollTo).toHaveBeenCalledWith({ top: 0, left: 0, behavior: 'auto' })
  })

  it('stays put on wide screens or without results', () => {
    media(false)
    scrollResultsBelowSticky(null, element(400))
    media(true)
    scrollResultsBelowSticky(null, null)
    expect(scrollTo).not.toHaveBeenCalled()
  })
})
