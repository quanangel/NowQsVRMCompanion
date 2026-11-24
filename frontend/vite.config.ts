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
