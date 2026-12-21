import { createThemeController } from '@madsholme/themes'
import { webuiV2 } from './webui'
import { store } from './format'
// Preserve the previous light/dark/system choice when adopting the shared theme registry.
try {
  if (!webuiV2 && !localStorage.getItem('devkit.swift-theme')) {
    const old = store.get('theme')
    localStorage.setItem(
      'devkit.swift-theme',
      old === 'light' ? 'rn-light' : old === 'auto' ? 'system' : 'rn'
    )
  }
} catch {
  /* Storage is optional. */
}
export const themeController = createThemeController({
  storageKey: webuiV2 ? 'devkit.v2.theme' : 'devkit.swift-theme',
  fallbackTheme: webuiV2 ? 'light' : 'rn',
})
themeController.init()
