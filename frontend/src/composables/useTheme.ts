import { ref, watch } from 'vue'

export type ThemeMode = 'light' | 'dark' | 'eye'

const STORAGE_KEY = 'beike_theme_mode'

function readSavedTheme(): ThemeMode {
  try {
    const val = localStorage.getItem(STORAGE_KEY)
    if (val === 'dark' || val === 'eye' || val === 'light') return val
  } catch {
    // 忽略本地存储读取异常
  }
  return 'light'
}

const themeMode = ref<ThemeMode>(readSavedTheme())

function syncDomTheme(mode: ThemeMode) {
  if (typeof document === 'undefined') return
  document.documentElement.dataset.theme = mode
  if (document.body) {
    document.body.dataset.theme = mode
  }
}

syncDomTheme(themeMode.value)

watch(themeMode, (mode) => {
  syncDomTheme(mode)
  try {
    localStorage.setItem(STORAGE_KEY, mode)
  } catch {
    // 忽略本地存储写入异常
  }
})

export function useTheme() {
  function setTheme(mode: ThemeMode) {
    themeMode.value = mode
  }

  function cycleTheme() {
    const order: ThemeMode[] = ['light', 'dark', 'eye']
    const idx = order.indexOf(themeMode.value)
    themeMode.value = order[(idx + 1) % order.length]
  }

  return {
    themeMode,
    setTheme,
    cycleTheme
  }
}
