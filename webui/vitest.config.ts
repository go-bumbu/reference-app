import { availableParallelism } from 'node:os'
import { fileURLToPath, URL } from 'node:url'
import { defineConfig } from 'vitest/config'
import vue from '@vitejs/plugin-vue'

// Node 25+ defines its own localStorage/sessionStorage globals (localStorage is undefined without
// --localstorage-file), which hide jsdom's storage. Turn Node's off in the test workers, on the Node
// versions that know the flag: an unknown flag would stop the workers from starting.
const nodeWebStorageOff = process.allowedNodeEnvironmentFlags.has('--experimental-webstorage')
    ? ['--no-experimental-webstorage']
    : []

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
        pool: 'forks',
        // Four forks at most, and no more than the machine has CPUs: CI's runner has two, and four
        // forks there would share them, running every test about twice as slowly.
        maxWorkers: Math.min(4, availableParallelism()),
        execArgv: nodeWebStorageOff,
        // `make ui-coverage` (npm run test:coverage) gates on these. Report in webui/coverage/ (gitignored).
        coverage: {
            provider: 'v8',
            include: ['src/**', 'scripts/**'],
            exclude: [
                '**/*.spec.ts',
                'src/__tests__/**',
                'src/test-setup.ts',
                'src/env.d.ts',
                'src/main.ts',
                'scripts/license-check.mjs',
                '**/*.d.ts'
            ],
            reporter: ['text-summary', 'html'],
            // A floor, not a target: the coverage measured on 2026-12-09 (statements 87.14, branches 85.8,
            // functions 81.81, lines 88.18), each rounded down to a multiple of 5. Raise them as coverage
            // grows; never lower one to make a change pass.
            thresholds: {
                statements: 85,
                branches: 85,
                functions: 80,
                lines: 85
            }
        }
    }
})
