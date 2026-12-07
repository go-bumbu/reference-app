import { fileURLToPath, URL } from 'node:url'
import { defineConfig } from 'vitest/config'
import vue from '@vitejs/plugin-vue'

export default defineConfig({
    plugins: [vue()],
    resolve: {
        alias: {
            '@': fileURLToPath(new URL('./src', import.meta.url))
        }
    },
    test: {
        environment: 'jsdom',
        globals: true,
        setupFiles: ['./src/test-setup.ts'],
        poolOptions: {
            forks: {
                // Node 25+ defines its own localStorage/sessionStorage globals (localStorage is
                // undefined without --localstorage-file). Vitest 3 does not replace globals Node
                // already defines, so they would hide jsdom's storage. Turn Node's off in the
                // test workers; on Node 22 and 24 the flag is already the default.
                execArgv: ['--no-experimental-webstorage']
            }
        }
    }
})
