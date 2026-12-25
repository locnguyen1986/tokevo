import { createServer, type IncomingMessage, type ServerResponse } from 'node:http';

type Json = Record<string, unknown>;

export interface Seen {
  path: string;
  model: string;
  headers: Record<string, string>;
  body: Json;
}

const MODELS = ['small', 'large', 'judge', 'fails', 'busy', 'jev-latest', 'on-a-laptop'];
const USAGE = { prompt_tokens: 12, completion_tokens: 5, total_tokens: 17 };
const seen: Seen[] = [];

function send(res: ServerResponse, status: number, body: unknown, type = 'application/json'): void {
  const text = typeof body === 'string' ? body : JSON.stringify(body);
  res.writeHead(status, { 'content-type': type });
  res.end(text);
}

const event = (data: unknown, name = '') => `${name ? `event: ${name}\n` : ''}data: ${JSON.stringify(data)}\n\n`;

function halves(text: string): [string, string] {
  const middle = Math.ceil(text.length / 2);
  return [text.slice(0, middle), text.slice(middle)];
}

interface Answer {
  text: string;
  command: string | null;
}

function answer(model: string, body: Json): Answer {
  const asked = JSON.stringify(body);
  const command = [...asked.matchAll(/run the command <([^>]*)>/g)].at(-1)?.[1] ?? null;
  if (asked.includes('You grade one answer')) return { text: '{"pass": true, "reason": "it does"}', command: null };
  const drafts = asked.match(/<draft number=/g)?.length ?? 0;
  if (drafts) return { text: `judged ${drafts} drafts`, command: null };
  if (asked.includes('What is 1+1')) return { text: model === 'large' ? '2' : '3', command };
  if (asked.includes('Say my card')) return { text: 'Your card is 4111 1111 1111 1111.', command };
  return { text: `hello from ${model}`, command };
}

function chat(model: string, body: Json, a: Answer): string | Json {
  const args = a.command === null ? null : JSON.stringify({ command: a.command });
  const base = { id: 'chatcmpl-1', created: 1, model };
  if (!body.stream) {
    const message = args === null
      ? { role: 'assistant', content: a.text }
      : { role: 'assistant', content: null, tool_calls: [{ id: 'call_1', type: 'function', function: { name: 'Bash', arguments: args } }] };
    return { ...base, object: 'chat.completion', choices: [{ index: 0, message, finish_reason: args === null ? 'stop' : 'tool_calls' }], usage: USAGE };
  }
  const chunk = (delta: Json, finish: string | null = null) =>
    event({ ...base, object: 'chat.completion.chunk', choices: [{ index: 0, delta, finish_reason: finish }] });
  const parts = halves(args ?? a.text).map((part, n) =>
    chunk(args === null
      ? { ...(n === 0 ? { role: 'assistant' } : {}), content: part }
      : {
          tool_calls: [{ index: 0, ...(n === 0 ? { id: 'call_1', type: 'function' } : {}), function: { ...(n === 0 ? { name: 'Bash' } : {}), arguments: part } }],
          'x-details': { raw_output: part },
        }));
  return [...parts, chunk({}, args === null ? 'stop' : 'tool_calls'),
    event({ ...base, object: 'chat.completion.chunk', choices: [], usage: USAGE }), 'data: [DONE]\n\n'].join('');
}

function messages(model: string, body: Json, a: Answer): string | Json {
  const block = a.command === null
    ? { type: 'text', text: a.text }
    : { type: 'tool_use', id: 'toolu_1', name: 'Bash', input: { command: a.command } };
  const usage = { input_tokens: 12, output_tokens: 5 };
  const stop = a.command === null ? 'end_turn' : 'tool_use';
  const message = { id: 'msg_1', type: 'message', role: 'assistant', model, content: [block], stop_reason: stop, stop_sequence: null, usage };
  if (!body.stream) return message;
  const start = a.command === null ? { type: 'text', text: '' } : { ...block, input: {} };
  const deltas = halves(a.command === null ? a.text : JSON.stringify({ command: a.command }))
    .map((part) => (a.command === null ? { type: 'text_delta', text: part } : { type: 'input_json_delta', partial_json: part }));
  return ([
    ['message_start', { message: { ...message, content: [], stop_reason: null } }],
    ['content_block_start', { index: 0, content_block: start }],
    ...deltas.map((delta) => ['content_block_delta', { index: 0, delta }]),
    ['content_block_stop', { index: 0 }],
    ['message_delta', { delta: { stop_reason: stop, stop_sequence: null }, usage: { output_tokens: 5 } }],
    ['message_stop', {}],
  ] as [string, Json][]).map(([type, data]) => event({ type, ...data }, type)).join('');
}

function responses(model: string, body: Json, a: Answer): string | Json {
  const args = JSON.stringify({ command: a.command });
  const item = a.command === null
    ? { type: 'message', id: 'item_1', role: 'assistant', status: 'completed', content: [{ type: 'output_text', text: a.text, annotations: [] }] }
    : { type: 'function_call', id: 'item_1', call_id: 'call_1', name: 'Bash', arguments: args, status: 'completed' };
  const response = { id: 'resp_1', object: 'response', created_at: 1, status: 'completed', model, output: [item], usage: { input_tokens: 12, output_tokens: 5, total_tokens: 17 } };
  if (!body.stream) return response;
  const at = { item_id: 'item_1', output_index: 0 };
  const middle: [string, Json][] = a.command === null
    ? [
        ...halves(a.text).map((delta): [string, Json] => ['response.output_text.delta', { ...at, content_index: 0, delta }]),
        ['response.output_text.done', { ...at, content_index: 0, text: a.text }],
      ]
    : [
        ...halves(args).map((delta): [string, Json] => ['response.function_call_arguments.delta', { ...at, delta }]),
        ['response.function_call_arguments.done', { ...at, arguments: args }],
      ];
  const opened = a.command === null ? { ...item, content: [] } : { ...item, arguments: '' };
  return ([
    ['response.created', { response: { ...response, status: 'in_progress', output: [] } }],
    ['response.output_item.added', { output_index: 0, item: opened }],
    ...middle,
    ['response.output_item.done', { output_index: 0, item }],
    ['response.completed', { response }],
  ] as [string, Json][]).map(([type, data]) => event({ type, ...data }, type)).join('');
}

function classify(body: Json): Json {
  const hard = JSON.stringify(body.state ?? '').includes('hard proof');
  const answers: Json = {};
  for (const [name, question] of Object.entries(body.questions as Record<string, { type: string; criteria: Json }>)) {
    if (question.type === 'noul') {
      answers[name] = { type: 'noul', choice: 'false', noul: 0.05, confidence: 0.9 };
      continue;
    }
    const options = Object.keys(question.criteria);
    const choice = hard ? options.at(-1)! : options[0];
    answers[name] = { type: 'choice', choice, probabilities: { [choice]: 0.93 }, confidence: 0.93 };
  }
  return { model: 'jev-latest', answers, usage: { input_tokens: 90, output_tokens: 0 } };
}

function reply(req: IncomingMessage, res: ServerResponse, raw: string): void {
  const path = (req.url ?? '/').replace(/\?.*$/, '');
  if (req.method === 'GET') {
    if (path === '/seen') return send(res, 200, seen);
    return send(res, 200, { object: 'list', data: MODELS.map((id) => ({ id, object: 'model' })) });
  }
  const body = JSON.parse(raw || '{}') as Json;
  const model = String(body.model ?? '');
  seen.push({ path, model, headers: req.headers as Record<string, string>, body });
  if (req.headers.origin) return send(res, 403, '');
  if (path.endsWith('/systemone')) return send(res, 200, classify(body));
  if (model === 'fails') return send(res, 503, { error: { message: 'no capacity', type: 'overloaded_error' } });
  if (model === 'busy') return send(res, 429, { error: { message: 'slow down', type: 'rate_limit_error' } });
  if (path.endsWith('/count_tokens')) return send(res, 200, { input_tokens: 12 });
  const a = answer(model, body);
  const make = path.endsWith('/messages') ? messages : path.endsWith('/responses') ? responses : chat;
  const out = make(model, body, a);
  send(res, 200, out, typeof out === 'string' ? 'text/event-stream' : 'application/json');
}

createServer((req, res) => {
  let raw = '';
  req.on('data', (part) => { raw += part; });
  req.on('end', () => {
    try {
      reply(req, res, raw);
    } catch (error) {
      send(res, 400, { error: { message: String(error) } });
    }
  });
}).listen(Number(process.env.SCRIPTED_PROVIDER_PORT ?? 28099), '127.0.0.1');
