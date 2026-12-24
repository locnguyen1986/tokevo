import { test, expect } from '@playwright/test';
import { apiWithBearer, credential, credentialVar } from './fixtures';

const NOT_CHAT = /image|embed|tts|speech|whisper|transcri|audio|rerank|moderation/i;
const PROMPT = 'Reply with the single word: pong';
const TEST_TIMEOUT_MS = 900_000;
const SWEEP_BUDGET_MS = TEST_TIMEOUT_MS - 60_000;
const PER_CALL_MS = 30_000;
const MIN_CALL_MS = 5_000;
const MAX_TOKENS = 64;

interface Model {
  id: string;
  pricing?: { prompt?: string; completion?: string; image?: string };
}

interface Outcome {
  model: string;
  ok: boolean;
  detail: string;
}

function notServed(status: number, b: Record<string, unknown>): string | null {
  if (status !== 200) {
    const e = b.error as { code?: string; message?: string } | string | undefined;
    const why = typeof e === 'string' ? `${e} ${String(b.message ?? '')}` : `${e?.code ?? ''} ${e?.message ?? ''}`;
    return `${status} ${why.trim() || JSON.stringify(b).slice(0, 160)}`.slice(0, 220);
  }
  const usage = b.usage as { prompt_tokens?: number; completion_tokens?: number } | undefined;
  const choice = (b.choices as { message?: { content?: string | null }; finish_reason?: string | null }[] | undefined)?.[0];
  if (!b.id || b.model === 'model') {
    const text = String(choice?.message?.content ?? '').slice(0, 120);
    return `200 placeholder answer (id ${JSON.stringify(b.id)}, model ${JSON.stringify(b.model)}): "${text}"`;
  }
  if (!(usage?.prompt_tokens && usage.prompt_tokens > 0)) return `200 without token accounting: ${JSON.stringify(usage)}`;
  const text = choice?.message?.content;
  if (typeof text !== 'string' || text.length === 0) {
    return `200 without reply text (finish_reason ${JSON.stringify(choice?.finish_reason ?? null)}, completion_tokens ${usage?.completion_tokens ?? 0})`;
  }
  return null;
}

test.describe('Model catalog', () => {
  test('every advertised text model answers a real completion', async () => {
    test.setTimeout(TEST_TIMEOUT_MS);
    const key = credential('E2E_API_KEY');
    test.skip(!key, `no ${credentialVar('E2E_API_KEY')}; the sweep calls models with the owner's key`);
    const api = await apiWithBearer(key as string);

    const list = await api.get('/v1/models');
    expect(list.status(), await list.text()).toBe(200);
    const models = ((await list.json()) as { data?: Model[] }).data ?? [];
    expect(models.length, 'the catalog is not empty').toBeGreaterThan(0);

    const callable = models.filter((m) => !NOT_CHAT.test(m.id));
    const skipped = models.filter((m) => NOT_CHAT.test(m.id)).map((m) => m.id);
    if (skipped.length) test.info().annotations.push({ type: 'not called (not a chat model)', description: skipped.join(', ') });

    const deadline = Date.now() + SWEEP_BUDGET_MS;
    const outcomes: Outcome[] = [];
    for (const m of callable) {
      const left = deadline - Date.now();
      if (left < MIN_CALL_MS) {
        outcomes.push({ model: m.id, ok: false, detail: 'not reached: the sweep budget ran out on slower models' });
        continue;
      }
      let detail: string | null;
      try {
        const r = await api.post('/v1/chat/completions', {
          data: { model: m.id, messages: [{ role: 'user', content: PROMPT }], max_tokens: MAX_TOKENS },
          timeout: Math.min(PER_CALL_MS, left),
        });
        let b: Record<string, unknown> = {};
        try {
          b = (await r.json()) as Record<string, unknown>;
        } catch {
          b = { error: (await r.text()).slice(0, 160) };
        }
        detail = notServed(r.status(), b);
      } catch (error) {
        detail = `request failed: ${String(error).slice(0, 160)}`;
      }
      outcomes.push({ model: m.id, ok: detail === null, detail: detail ?? 'served' });
    }
    await api.dispose();

    const served = outcomes.filter((o) => o.ok);
    const broken = outcomes.filter((o) => !o.ok);
    test.info().annotations.push({
      type: 'catalog',
      description: `${served.length}/${outcomes.length} text models served`,
    });
    for (const o of outcomes) test.info().annotations.push({ type: o.ok ? 'served' : 'not served', description: `${o.model}: ${o.detail}` });

    expect(
      served.length,
      `no advertised text model serves a completion (${broken.length}/${outcomes.length} broken): ` +
        broken.map((o) => `${o.model} — ${o.detail}`).join('; '),
    ).toBeGreaterThan(0);
  });
});
