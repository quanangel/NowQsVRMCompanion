import { defineConfig } from "vite";
import vue from "@vitejs/plugin-vue";
import wails from "@wailsio/runtime/plugins/vite";

// https://vitejs.dev/config/
export default defineConfig({
  server: {
    host: "127.0.0.1",
    port: Number(process.env.WAILS_VITE_PORT) || 9245,
    strictPort: true,
  },
  plugins: [vue(), wails("./bindings")],
  build: {
    // vendor-three（three.js + three-vrm）固有体积 ~750KB，属预期大小。
    chunkSizeWarningLimit: 800,
    // 记录 171：Debian 10 armhf 自带 WebKit2GTK 4.0 / 2.38.6（Safari 16.0 时代），
    // 不能解析 three.js 0.186 产物里的 class static initialization block
    // （`static { ... }`，Safari 16.4 才支持），主窗口会整页白屏（仅控制台 SyntaxError）。
    // 降到 es2020 + safari15 让打包器把它转译成旧 WebKit 可执行的写法。
    target: ["es2020", "safari15"],
    rolldownOptions: {
      output: {
        // 大依赖拆独立 vendor 块：three/VRM 只由主窗口加载，且利于缓存复用。
        codeSplitting: {
          groups: [
            { name: "vendor-three", test: /node_modules[\\/](three|@pixiv)[\\/]/ },
            { name: "vendor-vue", test: /node_modules[\\/](@vue|vue|@wailsio)[\\/]/ },
          ],
        },
      },
    },
  },
});
