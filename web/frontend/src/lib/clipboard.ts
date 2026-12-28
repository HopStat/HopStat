function legacyCopy(text: string): boolean {
  if (typeof document.execCommand !== 'function') return false

  const previous = document.activeElement instanceof HTMLElement ? document.activeElement : null
  const area = document.createElement('textarea')
  area.value = text
  area.setAttribute('readonly', '')
  area.style.position = 'fixed'
  area.style.top = '0'
  area.style.left = '-9999px'
  area.style.opacity = '0'
  // Inside an open modal, or its focus trap would pull focus back out.
  const host = previous?.closest('[role="dialog"]') ?? document.body
  host.appendChild(area)
  try {
    area.focus({ preventScroll: true })
    area.select()
    area.setSelectionRange(0, text.length)
    return document.execCommand('copy')
  } catch {
    return false
  } finally {
    area.remove()
    previous?.focus({ preventScroll: true })
  }
}

/**
 * Copies text and reports whether it worked. navigator.clipboard is missing on plain HTTP,
 * so a selection-based copy stands in for it.
 */
export async function copyToClipboard(text: string): Promise<boolean> {
  if (navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(text)
      return true
    } catch {
      // Permission denied or document not focused; try the fallback.
    }
  }
  return legacyCopy(text)
}
