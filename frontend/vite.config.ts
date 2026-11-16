import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

const ELEMENT_BOOT_RE =
  /node_modules\/(?:@popperjs\/|lodash-es\/|@element-plus\/icons-vue\/|element-plus\/es\/(?:utils|hooks|locale|directives|constants|_virtual|components\/(?:base|alert|button|config-provider|focus-trap|form|icon|input|loading|message|message-box|overlay|popper|scrollbar))\/)/

export default defineConfig({
  plugins: [vue()],
  server: { proxy: { '/api': (globalThis as any).process?.env?.API_TARGET || 'http://127.0.0.1:8088' } },
  build: {
    rollupOptions: {
      output: {
        manualChunks(id) {
          if (id.includes('node_modules/zrender')) return 'zrender'
          if (id.includes('node_modules/echarts') || id.includes('node_modules/vue-echarts'))
            return 'echarts'
          if (ELEMENT_BOOT_RE.test(id)) return 'element-core'
          if (id.includes('node_modules/vue') || id.includes('node_modules/@vue')) return 'vue'
        }
      }
    }
  }
})
