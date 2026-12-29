import {fileURLToPath, URL} from 'node:url'

import {defineConfig} from 'vite'
import vue from '@vitejs/plugin-vue'
import vueDevTools from 'vite-plugin-vue-devtools'

import path from 'path'
import {createSvgIconsPlugin} from "vite-plugin-svg-icons";

export default defineConfig({
    plugins: [
        vue(),
        vueDevTools(),
        createSvgIconsPlugin({
            iconDirs: [path.resolve(process.cwd(), 'src/assets/icons')],
            symbolId: 'icon-[dir]-[name]'
        })
    ],
    server: {
        port: 5174,
        strictPort: true,
        proxy: {
            '/admin': {target: 'http://127.0.0.1:8080', changeOrigin: false}
        }
    },
    preview: {
        port: 4174,
        strictPort: true,
        proxy: {
            '/admin': {target: 'http://127.0.0.1:8080', changeOrigin: false}
        }
    },
    build: {
        outDir: 'dist'
    },
    resolve: {
        alias: {
            '@': fileURLToPath(new URL('./src', import.meta.url))
        },
    },
    css: {
        preprocessorOptions: {
            scss: {
                additionalData: `@use "@/styles/variable.scss" as *;`
            }
        }
    }
})
