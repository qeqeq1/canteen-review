import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

// base 使用相对路径：同一份产物既能由 Go 在根路径托管，
// 也能放在任意子目录（例如校内网盘或 CDN 前缀）下访问。
// 前端使用 hash 路由，因此相对路径不会在深层路径下失效。
export default defineConfig({
  plugins: [vue()],
  base: './',
  build: {
    outDir: 'dist',
    assetsDir: 'assets',
    emptyOutDir: true,
    target: 'es2019',
  },
  server: {
    port: 5173,
    proxy: {
      '/api': {
        target: 'http://127.0.0.1:8080',
        changeOrigin: true,
      },
    },
  },
})
