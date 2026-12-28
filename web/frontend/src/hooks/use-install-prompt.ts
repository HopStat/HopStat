import { useSyncExternalStore } from 'react'
import { installMode, promptInstall, subscribeInstall, type InstallMode } from '@/lib/install-prompt'

export function useInstallPrompt(): { mode: InstallMode; prompt: () => Promise<boolean> } {
  const mode = useSyncExternalStore(subscribeInstall, () => installMode(), () => 'none' as const)
  return { mode, prompt: promptInstall }
}
