import { enableAutoUnmount } from '@vue/test-utils'
import { afterEach, vi } from 'vitest'

// An unmounted PrimeVue tooltip (v-tooltip, in AppNav) removes itself on a 0ms timer: its unmounted
// hook calls hide(el, 0). Run that timer before the next test, while jsdom is still up: left to fire
// after the file's teardown, it finds no document and fails the run. Vitest runs after-hooks in the
// reverse of their order, so this one, registered first, runs after the auto-unmount below. A test
// on fake timers would never see a real timer fire; its clock is its own.
afterEach(async () => {
    if (vi.isFakeTimers()) return
    await new Promise((resolve) => setTimeout(resolve, 0))
})

enableAutoUnmount(afterEach)

// jsdom does not implement ResizeObserver; PrimeVue's autoResize Textarea binds one.
if (typeof ResizeObserver === 'undefined') {
    globalThis.ResizeObserver = class ResizeObserver {
        observe() {}
        unobserve() {}
        disconnect() {}
    }
}

// jsdom does not implement matchMedia; useTheme() reads prefers-color-scheme.
if (typeof window !== 'undefined' && !window.matchMedia) {
    window.matchMedia = (query: string) =>
        ({
            matches: false,
            media: query,
            onchange: null,
            addEventListener() {},
            removeEventListener() {},
            addListener() {},
            removeListener() {},
            dispatchEvent() {
                return false
            }
        }) as MediaQueryList
}
