// The license policy of the web UI's npm dependencies, used by `make license-check` (scripts/license-check.mjs). It is
// the policy of the Go modules too: one file, zarf/allowedLicenses.json, whose "allowlist" and "maybelist"
// go-licence-detector reads. The "npmOverrides" key is the npm side's own; go-licence-detector ignores it.
import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

// The repo root, by path: Vite and Vitest rewrite `new URL(<path>, import.meta.url)` as an asset URL.
const repoRoot = join(dirname(fileURLToPath(import.meta.url)), '..', '..')

/**
 * @typedef {{ license: string, checked: string }} Override
 * @typedef {{ allowed: string[], overrides: Record<string, Override> }} Policy
 */

/**
 * The policy of zarf/allowedLicenses.json: the licenses go-licence-detector accepts (its allowlist and maybelist), and
 * the npm overrides, keyed <name>@<version>.
 *
 * @param {string} [path] the policy file, zarf/allowedLicenses.json of the repo by default
 * @returns {Policy}
 */
export function loadPolicy(path = join(repoRoot, 'zarf', 'allowedLicenses.json')) {
    const file = JSON.parse(readFileSync(path, 'utf8'))
    return {
        allowed: [...(file.allowlist ?? []), ...(file.maybelist ?? [])],
        overrides: file.npmOverrides ?? {}
    }
}

/**
 * Whether an SPDX license expression is allowed: an id on the allowlist, an OR expression with any allowed branch, or
 * an AND expression whose parts are all allowed. A missing license, UNKNOWN, UNLICENSED, and a license
 * license-checker only guessed from a file (it appends a *) are never allowed: they need an override.
 *
 * @param {string | undefined} expression
 * @param {string[]} allowed
 * @returns {boolean}
 */
export function isAllowed(expression, allowed) {
    if (!expression || expression.endsWith('*')) return false
    const tokens = expression.match(/\(|\)|[^\s()]+/g) ?? []
    let pos = 0
    const peek = () => tokens[pos]

    const atom = () => {
        const token = tokens[pos++]
        if (token === '(') {
            const value = or()
            if (tokens[pos++] !== ')') throw new Error('unbalanced parentheses')
            return value
        }
        if (token === undefined || token === ')') throw new Error('missing license id')
        // `<id> WITH <exception>`: the exception only grants extra rights, so the id decides.
        if (peek() === 'WITH') pos += 2
        return allowed.includes(token)
    }
    const and = () => {
        let value = atom()
        while (peek() === 'AND') {
            pos++
            value = atom() && value
        }
        return value
    }
    const or = () => {
        let value = and()
        while (peek() === 'OR') {
            pos++
            value = and() || value
        }
        return value
    }

    try {
        const value = or()
        return pos === tokens.length && value
    } catch {
        return false
    }
}

/**
 * The license a package counts as, after the overrides of the policy, and whether it is allowed.
 *
 * @param {string} name
 * @param {string} version
 * @param {string | undefined} license
 * @param {Policy} policy
 * @returns {{ ok: boolean, license: string }}
 */
export function verdict(name, version, license, policy) {
    const effective = policy.overrides[`${name}@${version}`]?.license ?? license ?? 'UNKNOWN'
    return { ok: isAllowed(effective, policy.allowed), license: effective }
}
