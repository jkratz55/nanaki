import { defineConfig } from '@hey-api/openapi-ts';

// The generated files include a small HTTP runtime that does not type-check
// under exactOptionalPropertyTypes. They are exempt from checking; the code that
// uses them is not, because their types still apply.
export default defineConfig({
  input: '../api/openapi/portal.yaml',
  output: {
    path: 'src/api/generated',
    header: ({ defaultValue }) => [...defaultValue, '// @ts-nocheck'],
  },
  plugins: [
    // Functions return what the Portal answered, or throw an ApiError (src/api/client.ts).
    { name: '@hey-api/client-fetch', throwOnError: true },
    '@hey-api/typescript',
    { name: '@hey-api/sdk', responseStyle: 'data' },
  ],
});
