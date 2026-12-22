/**
 * RuleTester cases for local/no-product-name-literal. The TypeScript parser comes through
 * eslint-config-next, so no direct dependency is needed.
 */
import { createRequire } from 'node:module';
import { describe, it } from 'vitest';
import { RuleTester } from 'eslint';
import rule from './no-product-name-literal.mjs';

const require = createRequire(import.meta.url);
const { parser } = createRequire(require.resolve('eslint-config-next'))('typescript-eslint');

RuleTester.describe = describe;
RuleTester.it = it;
RuleTester.itOnly = it.only;

const tester = new RuleTester({
  languageOptions: {
    parser,
    parserOptions: { ecmaFeatures: { jsx: true }, ecmaVersion: 'latest', sourceType: 'module' },
  },
});

const err = (word) => ({ messageId: 'literal', data: { word } });

tester.run('no-product-name-literal', rule, {
  valid: [
    // Identifier-shaped: joined through -, _, . or /.
    { code: "const a = 'keelgate-base';" },
    { code: "const a = 'keelgate-system';" },
    { code: "const a = 'keelgate.evoelsewhere.asia';" },
    { code: "const a = 'api.keelgate.local';" },
    { code: "const a = 'KEELGATE_API_KEY';" },
    { code: "const a = '@keelgate/hades';" },
    { code: "const a = 'keelgate/authz/allow';" },
    { code: "const a = 'github.com/evoelsewhere/keelgate/docs';" },
    { code: "const a = 'keelgate.evoelsewhere.asia/inference-provider=true';" },
    { code: 'const a = `${x}/v1/mcp/keelgate`;' },
    // Whole words only.
    { code: "const a = 'keelgatet';" },
    { code: "const a = 'deckeelgate';" },
    // Positions that name things rather than say them.
    { code: "import keelgate from 'keelgate';" },
    { code: "export { x } from 'keelgate';" },
    { code: "const v = claims['keelgate'];" },
    { code: "const o = { 'keelgate': 1, keelgate: 2 };" },
    { code: "type T = 'keelgate' | 'other';" },
    { code: "const o = { keelgate: 'a value without the word' };" },
    // Non-string literals and other text.
    { code: 'const n = 42;' },
    { code: 'const el = <p>Control plane for agents.</p>;' },
    { code: 'const el = <Text>Runs on the base image.</Text>;' },
    // Comments are not literals.
    { code: '// keelgate is the product\nconst a = 1;' },
  ],
  invalid: [
    { code: "const a = 'Log out of keelgate?';", errors: [err('keelgate')] },
    { code: "const a = 'Stopped by Keelgate';", errors: [err('Keelgate')] },
    { code: "const a = 'KEELGATE';", errors: [err('KEELGATE')] },
    { code: "const a = 'keelgate';", errors: [err('keelgate')] },
    { code: 'const a = "keelgate";', errors: [err('keelgate')] },
    // Sentence punctuation does not join: a full stop at the end is prose.
    { code: "const a = 'provisioned in keelgate.';", errors: [err('keelgate')] },
    { code: "const a = 'keelgate. Then more.';", errors: [err('keelgate')] },
    { code: 'const a = "keelgate\'s policy engine";', errors: [err('keelgate')] },
    // Template literal chunks, with and without expressions.
    { code: 'const a = `Message keelgate…`;', errors: [err('keelgate')] },
    { code: 'const a = `model_provider = "keelgate"\\nmodel = ${m}`;', errors: [err('keelgate')] },
    { code: 'const a = `${x} paused this run; keelgate gave up`;', errors: [err('keelgate')] },
    // JSX text and JSX attribute strings.
    { code: 'const el = <h1>How can keelgate help?</h1>;', errors: [err('keelgate')] },
    {
      code: 'const el = <Field description="keelgate gives up after this window." />;',
      errors: [err('keelgate')],
    },
    {
      code: 'const el = <Text>Real-time overview of the keelgate control plane.</Text>;',
      errors: [err('keelgate')],
    },
    // One report per literal, however many words it holds.
    { code: "const a = 'keelgate and keelgate gateway';", errors: [err('keelgate')] },
    // A property value is copy even when the key is not.
    {
      code: "const o = { description: 'inside keelgate: a run finishes' };",
      errors: [err('keelgate')],
    },
  ],
});
