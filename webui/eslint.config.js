// ESLint flat config, run by `make ui-lint`. The recommended rule sets of ESLint, typescript-eslint and
// eslint-plugin-vue, then eslint-config-prettier last, which turns off every rule Prettier already owns, so the two
// never disagree. Turn a rule off only with a comment saying why it is wrong here, never because the current code
// breaks it.
import js from '@eslint/js'
import prettier from 'eslint-config-prettier'
import vue from 'eslint-plugin-vue'
import globals from 'globals'
import tseslint from 'typescript-eslint'

export default tseslint.config(
    {
        ignores: ['dist/', 'coverage/', 'node_modules/']
    },
    js.configs.recommended,
    ...tseslint.configs.recommended,
    ...vue.configs['flat/recommended'],
    {
        files: ['**/*.vue'],
        languageOptions: {
            parserOptions: { parser: tseslint.parser }
        }
    },
    {
        files: ['src/**'],
        languageOptions: { globals: globals.browser }
    },
    {
        files: ['*.ts', '*.js', 'scripts/**'],
        languageOptions: { globals: globals.node }
    },
    prettier
)
