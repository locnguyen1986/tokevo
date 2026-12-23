import type { E2EConfig } from 'e2e';
import { web } from '@e2e-dev/web';
import { createOpenAICompatible } from '@ai-sdk/openai-compatible';

const llm = createOpenAICompatible({
  name: 'llm',
  baseURL: process.env.LLM_BASE_URL ?? 'http://llm.unset.invalid/v1',
  apiKey: process.env.LLM_API_KEY ?? 'unset-in-replay',
  supportsStructuredOutputs: true,
});

const apiKey = process.env.E2E_API_KEY?.trim();

export default {
  projectId: 'tokevo-qa',
  tests: ['tests/**/*.e2e.ts'],
  targets: [
    {
      name: 'web',
      engine: web({ browser: 'chromium' }),
      app: { url: process.env.APP_URL ?? process.env.QA_BASE_URL ?? 'http://127.0.0.1:3001', identity: 'tokevo-web' },
    },
  ],
  ...(apiKey ? { secrets: { 'api-key': apiKey } } : {}),
  agents: {
    default: {
      model: llm.chatModel(process.env.QA_MODEL ?? 'claude-haiku-4-5-20251001'),
      system: 'You are QA for the Tokevo console. Act only through visible controls and verify every outcome on screen.',
      context: 'Create nothing and spend no credits. Sessions come from a preview login or an API key; there is no password login here. The navigation rail has a Workspace group (Home, Analytics, People, Agents) and an Organization group.',
    },
  },
  timeout: 120_000,
  retries: 0,
  video: 'off',
  trace: 'retain-on-failure',
  cache: process.env.CI ? 'read-only' : 'read-write',
} satisfies E2EConfig;
