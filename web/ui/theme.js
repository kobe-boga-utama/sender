const KEY = 'sender-theme'

export const getTheme = () => localStorage.getItem(KEY) || 'system'

export function applyTheme(t = getTheme()) {
  const dark = t === 'dark' || (t === 'system' && matchMedia('(prefers-color-scheme: dark)').matches)
  document.documentElement.classList.toggle('dark', dark)
}

export function setTheme(t) {
  localStorage.setItem(KEY, t)
  applyTheme(t)
}

// ikuti perubahan tema OS saat mode "sistem"
matchMedia('(prefers-color-scheme: dark)').addEventListener('change', () => {
  if (getTheme() === 'system') applyTheme('system')
})
