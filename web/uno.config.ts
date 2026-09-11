import { defineConfig, presetWind3 } from 'unocss'

export default defineConfig({
  presets: [presetWind3],
  theme: {
    colors: {
      bg: '#0f1115',
      panel: '#171a21',
      panel2: '#1e222b',
      border: '#2a2f3a',
      text: '#e6e9ef',
      muted: '#8b93a3',
      accent: '#4c8dff',
      accent2: '#3a7bd5',
      ok: '#34d399',
      warn: '#fbbf24',
      err: '#f87171',
    },
  },
})
