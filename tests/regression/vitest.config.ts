import { resolve } from 'node:path';
import { defineConfig } from 'vitest/config';

export default defineConfig({
    resolve: { alias: { '@': resolve(import.meta.dirname, '../../resources/js') } },
    test: { environment: 'node', include: ['tests/regression/*.regression.tsx'] },
});
