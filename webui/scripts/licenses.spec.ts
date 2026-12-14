import { mkdtempSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'
import { isAllowed, loadPolicy, verdict } from './licenses.mjs'

const allowed = ['MIT', 'ISC', 'Apache-2.0', 'OFL-1.1']

describe('isAllowed', () => {
    it('accepts a license on the allowlist', () => {
        expect(isAllowed('MIT', allowed)).toBe(true)
    })

    it('rejects a license off the allowlist', () => {
        expect(isAllowed('GPL-2.0-only', allowed)).toBe(false)
    })

    it('rejects a missing or unknown license', () => {
        expect(isAllowed(undefined, allowed)).toBe(false)
        expect(isAllowed('', allowed)).toBe(false)
        expect(isAllowed('UNKNOWN', allowed)).toBe(false)
        expect(isAllowed('UNLICENSED', allowed)).toBe(false)
    })

    it('rejects a license license-checker only guessed from a file (trailing *)', () => {
        expect(isAllowed('MIT*', allowed)).toBe(false)
    })

    it('accepts an OR expression when any branch is allowed', () => {
        expect(isAllowed('(MIT OR GPL-2.0-only)', allowed)).toBe(true)
        expect(isAllowed('GPL-2.0-only OR LGPL-2.1-only', allowed)).toBe(false)
    })

    it('accepts an AND expression only when every part is allowed', () => {
        expect(isAllowed('MIT AND ISC', allowed)).toBe(true)
        expect(isAllowed('(MIT AND GPL-2.0-only)', allowed)).toBe(false)
    })

    it('reads nested expressions', () => {
        expect(isAllowed('(MIT AND (ISC OR GPL-2.0-only))', allowed)).toBe(true)
        expect(isAllowed('(GPL-2.0-only AND (ISC OR MIT))', allowed)).toBe(false)
    })

    it('judges a WITH exception by its license id', () => {
        expect(isAllowed('Apache-2.0 WITH LLVM-exception', allowed)).toBe(true)
        expect(isAllowed('GPL-2.0-only WITH Classpath-exception-2.0', allowed)).toBe(false)
    })

    it('rejects a malformed expression', () => {
        expect(isAllowed('(MIT', allowed)).toBe(false)
        expect(isAllowed('MIT OR', allowed)).toBe(false)
        expect(isAllowed('MIT ISC', allowed)).toBe(false)
    })
})

describe('verdict', () => {
    const policy = {
        allowed,
        overrides: { 'odd-pkg@1.0.0': { license: 'MIT', checked: 'https://example.org/odd-pkg' } }
    }

    it('applies an override for that exact name and version', () => {
        expect(verdict('odd-pkg', '1.0.0', 'UNKNOWN', policy)).toEqual({ ok: true, license: 'MIT' })
    })

    it('does not apply an override to another version', () => {
        expect(verdict('odd-pkg', '1.0.1', 'UNKNOWN', policy)).toEqual({
            ok: false,
            license: 'UNKNOWN'
        })
    })

    it('reports a missing license as UNKNOWN', () => {
        expect(verdict('bare', '2.0.0', undefined, policy)).toEqual({
            ok: false,
            license: 'UNKNOWN'
        })
    })
})

describe('loadPolicy', () => {
    const write = (content: object) => {
        const path = join(mkdtempSync(join(tmpdir(), 'licenses-')), 'allowedLicenses.json')
        writeFileSync(path, JSON.stringify(content))
        return path
    }

    it('allows the allowlist and the maybelist of go-licence-detector, and reads the npm overrides', () => {
        const override = { license: 'MIT', checked: 'https://example.org' }
        const policy = loadPolicy(
            write({
                allowlist: ['MIT'],
                maybelist: ['MPL-2.0'],
                npmOverrides: { 'a@1.0.0': override }
            })
        )
        expect(policy).toEqual({ allowed: ['MIT', 'MPL-2.0'], overrides: { 'a@1.0.0': override } })
    })

    it('treats missing keys as empty', () => {
        expect(loadPolicy(write({}))).toEqual({ allowed: [], overrides: {} })
    })

    it('reads the repo policy, the one the Go license check uses', () => {
        expect(loadPolicy().allowed).toContain('MIT')
    })
})
