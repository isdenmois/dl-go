import { defineConfig, presetWind3 } from 'unocss'

export default defineConfig({
  presets: [presetWind3],
  theme: {
    colors: {
      // Cool "transfer desk" palette at night: blue-slate surfaces (never
      // pure black), petrol teal brightened for contrast on dark, functional
      // colors in their dark-optimized shades.
      bg: '#0d151d',
      panel: '#141e28',
      panel2: '#1c2836',
      border: '#2a3a4a',
      text: '#e7edf3',
      muted: '#8fa0b0',
      accent: '#38b6c9',
      accent2: '#5ac9da',
      ink: '#07272d',
      ok: '#34d399',
      warn: '#fbbf24',
      err: '#f87171',
    },
    fontFamily: {
      sans: 'ui-sans-serif, system-ui, -apple-system, "Segoe UI", Roboto, "Helvetica Neue", Arial, "Noto Sans", sans-serif',
      mono: 'ui-monospace, "SF Mono", SFMono-Regular, "Cascadia Mono", Menlo, Consolas, "Liberation Mono", monospace',
    },
    boxShadow: {
      panel: '0 1px 2px rgb(0 0 0 / 0.35)',
      toast: '0 8px 24px rgb(0 0 0 / 0.5)',
    },
    animation: {
      keyframes: {
        'toast-in':
          '{from{opacity:0;transform:translate(-50%,10px)}to{opacity:1;transform:translate(-50%,0)}}',
        indeterminate: '{from{transform:translateX(-100%)}to{transform:translateX(300%)}}',
      },
      durations: {
        'toast-in': '.22s',
        indeterminate: '1.4s',
      },
      timingFns: {
        'toast-in': 'ease-out',
        indeterminate: 'ease-in-out',
      },
      counts: {
        indeterminate: 'infinite',
      },
    },
  },
})
