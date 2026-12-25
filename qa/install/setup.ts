import { readFileSync, writeFileSync } from 'node:fs';
import path from 'node:path';
import { PROVIDER, SMALL, STATE, call, cli, eventually, ok, up, type Install, type Json, type Person } from './install';

async function signIn(email: string, password: string): Promise<Person> {
  const session = await ok('POST', '/auth/password/login', null, { email, password });
  const identity = await ok('GET', '/v1/me/identity', session.access_token);
  return { id: String(identity.id), email, password, token: session.access_token, refresh: session.refresh_token };
}

async function must(method: string, address: string, token: string, data?: unknown): Promise<any> {
  const r = await call(method, address, token, data);
  if (r.status >= 300) throw new Error(`${method} ${address} answered ${r.status}: ${r.text.slice(0, 400)}`);
  return r.body;
}

export default async function setup(): Promise<void> {
  const start = up();
  const lite = JSON.parse(readFileSync(path.join(process.env.TOKEVO_LITE_HOME!, 'state.json'), 'utf8')) as Json;
  const owner = await signIn(lite.admin_email, lite.admin_password);

  const models = Object.fromEntries(['small', 'large', 'judge', 'fails', 'busy'].map((id) => [id, { input: id === 'large' ? 10 : 1, output: id === 'large' ? 30 : 2 }]));
  const file = path.join(path.dirname(STATE), 'tokevo.yaml');
  writeFileSync(file, JSON.stringify({ providers: [{ name: 'scripted', base_url: `${PROVIDER}/v1`, key_env: 'SCRIPTED_KEY', models }] }));
  const applied = cli(['admin', 'apply', file], { env: { SCRIPTED_KEY: 'scripted' } });
  if (applied.code !== 0) throw new Error(`the scripted provider was not added: ${applied.out}`);

  await must('POST', '/v1/admin/providers', owner.token, { name: 'jev', vendor: 'jev', base_url: `${PROVIDER}/v1/`, api_key: 'scripted', active: true });
  const classifier = cli(['admin', 'provider', 'add', '--preset', 'compatible', '--name', 'jev', '--base-url', `${PROVIDER}/v1/`, '--api-key-env', 'SCRIPTED_KEY',
    '--models', 'jev-latest', '--price-in', '0.05', '--price-out', '0'], { env: { SCRIPTED_KEY: 'scripted' } });
  if (classifier.code !== 0) throw new Error(`the classifier was not added: ${classifier.out}`);

  const organizations = (await must('GET', '/v1/me/organizations', owner.token)).data as Json[];
  const organization = organizations.find((o) => o.active)!.id as number;
  const invite = await must('POST', '/v1/admin/active-org/invites', owner.token, { email: 'member@example.com', role: 'member' });
  const token = invite.data.invite_token as string;
  const password = 'a long enough password';
  const joined = await call('POST', '/auth/password/invitation', null, { token, name: 'Mia Member', password });
  if (joined.status !== 201) throw new Error(`the member could not create an account: ${joined.status} ${joined.text}`);
  await must('POST', `/v1/invites/${token}/accept`, joined.body.access_token);
  await eventually('the member can work in the organization',
    () => call('PUT', '/v1/me/active-organization', joined.body.access_token, { organization_id: organization }), (r) => r.status < 300);
  const member = await signIn('member@example.com', password);

  const state: Install = { owner, member, key: start.api_key, model: SMALL, organization };
  writeFileSync(STATE, JSON.stringify(state), { mode: 0o600 });
}
