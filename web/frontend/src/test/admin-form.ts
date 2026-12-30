import { fireEvent, screen, within } from '@testing-library/react'
import en from '@/i18n/en.json'

/** English text for a key, so tests name the same strings the page looks up. */
export function tr(key: keyof typeof en): string {
  return en[key]
}

/** The control in the same block as a label. The admin forms do not link the two. */
export function field(label: string, index = 0): HTMLInputElement {
  const labels = within(screen.queryByRole('dialog') ?? document.body).getAllByText(label, { selector: 'label' })
  const control = labels[index].parentElement?.querySelector('input, textarea, button')
  if (!control) throw new Error(`no control for label ${label}`)
  return control as HTMLInputElement
}

export function type(input: HTMLElement, value: string) {
  fireEvent.change(input, { target: { value } })
}

/** Picks an option of a Radix select, by keyboard because jsdom has no pointer events. */
export function choose(trigger: HTMLElement, option: string) {
  fireEvent.keyDown(trigger, { key: 'Enter' })
  fireEvent.keyDown(screen.getByRole('option', { name: option }), { key: 'Enter' })
}

/** A promise settled by the test, for holding a response back. */
export function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (reason: unknown) => void
  const promise = new Promise<T>((res, rej) => { resolve = res; reject = rej })
  return { promise, resolve, reject }
}
