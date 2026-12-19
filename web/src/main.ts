import { createPinia } from 'pinia'
import { createApp } from 'vue'
// Tailwind-v3-compatible CSS reset (matches presetWind3); must precede uno utilities.
import '@unocss/reset/tailwind.css'
import 'virtual:uno.css'
import './style.css'
import App from './App.vue'

createApp(App).use(createPinia()).mount('#app')
