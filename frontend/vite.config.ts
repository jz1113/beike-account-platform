import {defineConfig} from 'vite'
import vue from '@vitejs/plugin-vue'
export default defineConfig({
  plugins:[vue()],
  server:{proxy:{'/api':(globalThis as any).process?.env?.API_TARGET||'http://127.0.0.1:8088'}},
  build:{rollupOptions:{output:{manualChunks(id){
    if(id.includes('node_modules/element-plus')||id.includes('node_modules/@element-plus'))return 'element-plus'
    if(id.includes('node_modules/echarts')||id.includes('node_modules/vue-echarts')||id.includes('node_modules/zrender'))return 'echarts'
    if(id.includes('node_modules/vue')||id.includes('node_modules/@vue'))return 'vue'
  }}}}
})
