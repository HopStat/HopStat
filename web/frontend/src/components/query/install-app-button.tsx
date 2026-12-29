import { useState } from 'react'
import { Share, SquarePlus, Smartphone } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { useI18n } from '@/contexts/i18n-context'
import { useInstallPrompt } from '@/hooks/use-install-prompt'

export function InstallAppButton() {
  const { t } = useI18n()
  const { mode, prompt } = useInstallPrompt()
  const [iosOpen, setIosOpen] = useState(false)

  if (mode === 'none') return null

  function handleClick() {
    if (mode === 'prompt') {
      // The browser may refuse to show its dialog; there is nothing to do about it here.
      prompt().catch(() => {})
      return
    }
    setIosOpen(true)
  }

  const steps = [
    { icon: Share, text: t('query.install_ios_step1') },
    { icon: SquarePlus, text: t('query.install_ios_step2') },
    { icon: Smartphone, text: t('query.install_ios_step3') },
  ]

  return (
    <>
      <Button
        variant="outline"
        size="icon"
        className="query-header__theme query-header__install h-7 w-7 rounded-md shrink-0"
        onClick={handleClick}
        aria-label={t('query.install_app')}
        title={t('query.install_app')}
      >
        <Smartphone className="w-3.5 h-3.5" />
      </Button>

      {mode === 'ios' && (
        <Dialog open={iosOpen} onOpenChange={setIosOpen}>
          <DialogContent className="w-[calc(100%-2rem)] max-w-sm gap-3 p-5 text-left">
            <DialogHeader className="text-left">
              <DialogTitle>{t('query.install_ios_title')}</DialogTitle>
              <DialogDescription>{t('query.install_ios_intro')}</DialogDescription>
            </DialogHeader>
            <ol className="grid gap-2.5">
              {steps.map(({ icon: Icon, text }, i) => (
                <li key={i} className="flex items-start gap-3 text-sm">
                  <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-md border border-border bg-muted">
                    <Icon className="h-4 w-4" aria-hidden />
                  </span>
                  <span className="pt-1">{text}</span>
                </li>
              ))}
            </ol>
          </DialogContent>
        </Dialog>
      )}
    </>
  )
}
