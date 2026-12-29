import { useCallback, useRef, useState } from 'react'
import { copyToClipboard } from '@/lib/clipboard'

/**
 * Copy state shared by every way of copying one result, so clicking the result itself
 * gives the same acknowledgement as pressing the button.
 */
export function useCopyFeedback(text: () => string) {
  const [copied, setCopied] = useState(false)
  const timerRef = useRef<ReturnType<typeof setTimeout>>(undefined)

  const copy = useCallback(() => {
    void copyToClipboard(text()).then(ok => {
      if (!ok) return
      setCopied(true)
      // A repeat copy restarts the two seconds instead of being cut short by the first timer.
      clearTimeout(timerRef.current)
      timerRef.current = setTimeout(() => setCopied(false), 2000)
    })
  }, [text])

  return { copied, copy }
}

/** True when the click was the end of a text selection rather than a plain click. */
export function isTextSelectionClick(): boolean {
  return (window.getSelection()?.toString().trim().length ?? 0) > 0
}
