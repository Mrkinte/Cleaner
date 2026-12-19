import { fileURLToPath, URL } from "node:url"
import { defineConfig } from "vite"
import type { Plugin } from "vite"
import vue from "@vitejs/plugin-vue"
import Components from "unplugin-vue-components/vite"
import { NaiveUiResolver } from "unplugin-vue-components/resolvers"

// 构建产物由后端在运行时注入真实前缀；开发环境固定为根路径。
function appBase(): Plugin {
  return {
    name: "cleaner-app-base",
    transformIndexHtml(html, ctx) {
      if (ctx.server) {
        return html
          .replaceAll("__APP_BASE_HREF__", "/")
          .replaceAll("__APP_BASE_PATH__", "/")
      }
      return html
    },
  }
}

// NaiveUI 必须按需引入：全量引入会让 JS 体积突破 1MB。
export default defineConfig({
  base: "./",
  plugins: [
    appBase(),
    vue(),
    Components({
      resolvers: [NaiveUiResolver()],
      dts: "src/components.d.ts",
    }),
  ],
  resolve: {
    alias: {
      "@": fileURLToPath(new URL("./src", import.meta.url)),
    },
  },
  server: {
    port: 5173,
    host: "0.0.0.0",
    proxy: {
      "/api": {
        target: "http://127.0.0.1:9090",
        changeOrigin: true,
      },
    },
  },
  build: {
    outDir: "dist",
    emptyOutDir: true,
    chunkSizeWarningLimit: 900,
  },
})
