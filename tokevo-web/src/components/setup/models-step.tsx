import { useMemo, useState } from "react";
import { Link } from "@tanstack/react-router";
import { Loader2, Search } from "lucide-react";
import { Button, Checkbox, Input, Label, Switch } from "@tokevo/ui";
import { PROVIDERS_HREF } from "@/components/workspace/nav-model";
import { UpstreamHeadersEditor } from "@/components/providers/upstream-headers-editor";
import { headersFromRows, upstreamHeadersError, type UpstreamHeaderRow } from "@/components/providers/upstream-headers";
import { findModels, saveModels, type ExistingProvider, type ProviderDraft } from "@/services/provider-setup-service";
import {
  PROVIDER_PRESETS,
  microPer1K,
  normalizeAddress,
  orderModels,
  parseModelIds,
  presetOf,
  presetOfKey,
  priceLines,
  providerProblem,
  typedPrice,
  type FoundModel,
} from "./setup-model";
import { Choice, FIELD, Note, Problem, Step } from "./setup-ui";

export interface CatalogModel {
  id: string;
  model_display_name?: string;
}

interface Row {
  model: FoundModel;
  on: boolean;
  input: string;
  output: string;
}

const PAGE = 40;
const count = (n: number) => `${n} model${n === 1 ? "" : "s"}`;

export function ModelsStep({ catalog, demoOnly, canAdd, canBringKeys, onSaved }: {
  catalog: CatalogModel[] | null;
  demoOnly: boolean;
  canAdd: boolean;
  canBringKeys: boolean;
  onSaved: () => Promise<void>;
}) {
  const [adding, setAdding] = useState(false);
  const ready = catalog !== null && catalog.length > 0 && !demoOnly;

  if (catalog === null) {
    return <Step id="models" title="Models" state=""><p role="status" className="text-sm text-muted-foreground">Checking which models are ready…</p></Step>;
  }
  if (ready && !adding) {
    const names = catalog.slice(0, 5).map((model) => model.id).join(", ");
    return (
      <Step id="models" title="Models" state={`${count(catalog.length)} ready`}>
        <div className="flex flex-wrap items-center justify-between gap-3">
          <p className="min-w-0 flex-1 basis-64 break-words text-sm leading-relaxed">
            {names}{catalog.length > 5 ? ` and ${catalog.length - 5} more` : ""}
          </p>
          {canAdd ? <Button variant="outline" size="lg" onClick={() => setAdding(true)}>Add another provider</Button> : null}
        </div>
      </Step>
    );
  }
  if (!canAdd) {
    return (
      <Step id="models" title="Models" state={demoOnly ? "Demo only" : "None yet"}>
        {canBringKeys ? (
          <>
            <Note>Add your organization’s own provider key to start using its models.</Note>
            <Button asChild size="lg"><Link to={PROVIDERS_HREF}>Add a provider key</Link></Button>
          </>
        ) : (
          <Note>Ask the person who runs this Tokevo server to add a model provider. This page picks it up as soon as it is there.</Note>
        )}
      </Step>
    );
  }
  return (
    <AddProvider
      intro={demoOnly ? "A demo model that returns fixed text is ready for trying things out. Add a real provider for your team." : null}
      onCancel={ready ? () => setAdding(false) : undefined}
      onSaved={async () => { await onSaved(); setAdding(false); }}
    />
  );
}

function AddProvider({ intro, onCancel, onSaved }: { intro: string | null; onCancel?: () => void; onSaved: () => Promise<void> }) {
  const [source, setSource] = useState<"key" | "own">("key");
  const [advanced, setAdvanced] = useState(false);
  // In the simple form, empty until the person corrects or fills in the provider.
  const [presetId, setPresetId] = useState("");
  const [name, setName] = useState("");
  const [address, setAddress] = useState("");
  const [secret, setSecret] = useState("");
  const [headers, setHeaders] = useState<UpstreamHeaderRow[]>([]);
  const [ids, setIds] = useState("");
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const [found, setFound] = useState<{ draft: ProviderDraft; label: string; rows: Row[]; existing?: ExistingProvider } | null>(null);

  const own = !advanced && source === "own";
  const recognised = presetOfKey(secret);
  const chosenId = presetId || (advanced ? "google" : recognised?.id ?? "");
  const preset = presetOf(own ? "custom" : chosenId);
  const label = advanced ? preset.label : own ? "Your server" : preset.label;

  function draft(): ProviderDraft | string {
    if (!advanced && !own) {
      if (!secret.trim()) return "Paste a key from your model provider.";
      if (!chosenId) return "Choose the provider this key is from.";
    }
    const url = normalizeAddress(address.trim() || preset.baseUrl);
    if (!url) return "Enter the full API address, starting with http:// or https://.";
    if (!secret.trim() && preset.vendor !== "custom") return `Paste your ${preset.label} key.`;
    const badHeader = advanced ? upstreamHeadersError(headers) : null;
    if (badHeader) return badHeader;
    const fallback = preset.id === "custom" ? new URL(url).host : preset.label;
    const typed = advanced ? name.trim() : "";
    return {
      vendor: preset.vendor,
      name: typed || fallback,
      autoName: !typed,
      baseUrl: url,
      apiKey: secret.trim(),
      headers: advanced ? headersFromRows(headers) : {},
      modelIds: parseModelIds(advanced ? ids : preset.unlisted ?? ""),
    };
  }

  async function find(event: React.FormEvent) {
    event.preventDefault();
    if (busy) return;
    const next = draft();
    if (typeof next === "string") return setProblem(next);
    setBusy(true);
    setProblem(null);
    try {
      const { models, existing } = await findModels(next);
      if (models.length === 0) {
        setProblem("The provider answered, but listed no models. Turn on Advanced and type the model IDs you want.");
        return;
      }
      const inUse = models.filter((model) => model.priceSource === "current").map((model) => model.id);
      const ticked = [...new Set([...inUse, ...(next.modelIds.length > 0 ? next.modelIds : models.filter((model) => model.suggested).map((model) => model.id))])];
      const rows = orderModels(models, ticked).map((model): Row => {
        const price = typedPrice(model.lines);
        const free = own && !model.lines;
        return { model, on: ticked.includes(model.id), input: free ? "0" : price.input, output: free ? "0" : price.output };
      });
      setFound({ draft: next, label: preset.id === "custom" && !own ? next.name : label, rows, existing });
    } catch (failure) {
      setProblem(providerProblem(failure instanceof Error ? failure.message : "The provider could not be checked."));
    } finally {
      setBusy(false);
    }
  }

  function reset() {
    setSecret("");
    setName("");
    setAddress("");
    setIds("");
    setHeaders([]);
    setProblem(null);
    setPresetId("");
  }

  if (found) {
    return (
      <PriceList
        {...found}
        onBack={() => setFound(null)}
        onSaved={onSaved}
      />
    );
  }

  return (
    <Step id="models" title="Add your models" state="Everything else needs this">
      {intro ? <Note>{intro}</Note> : null}
      <form onSubmit={find} noValidate className="space-y-4" aria-busy={busy}>
        {!advanced ? (
          <>
            <div role="group" aria-label="Where your models come from" className="grid gap-2 sm:grid-cols-2">
              <Choice on={!own} disabled={busy} title="A provider key" sub="OpenAI, Anthropic, OpenRouter and more" onClick={() => { setSource("key"); reset(); }} />
              <Choice on={own} disabled={busy} title="Your own server" sub="Ollama, vLLM or a gateway" onClick={() => { setSource("own"); reset(); }} />
            </div>
            {own ? (
              <Field id="setup-address" label="Server address" value={address} onChange={setAddress} placeholder="http://192.168.1.20:11434/v1" disabled={busy} />
            ) : null}
            <Field id="setup-key" label={own ? "API key, if it needs one" : "API key"} value={secret} onChange={(value) => { setSecret(value); setPresetId(""); }} secret placeholder={own ? "Optional" : "Paste the key"} disabled={busy} />
            {!own && secret.trim() ? (
              <div className="space-y-1.5">
                <Label htmlFor="setup-provider">{recognised ? "Provider, recognised from the key" : "Which provider is this key from?"}</Label>
                <ProviderSelect value={chosenId} disabled={busy} onChange={setPresetId} options={PROVIDER_PRESETS.filter((option) => option.baseUrl)} />
              </div>
            ) : null}
          </>
        ) : (
          <div className="grid gap-4 sm:grid-cols-2">
            <div className="space-y-1.5">
              <Label htmlFor="setup-provider">Provider</Label>
              <ProviderSelect value={chosenId} disabled={busy} options={PROVIDER_PRESETS}
                onChange={(id) => { reset(); setPresetId(id); setIds(presetOf(id).unlisted ?? ""); }} />
            </div>
            <Field id="setup-name" label="Name" value={name} onChange={setName} placeholder={preset.id === "custom" ? "My provider" : preset.label} disabled={busy} />
            <div className="sm:col-span-2">
              <Field id="setup-address" label="API address" value={address} onChange={setAddress} placeholder={preset.baseUrl || "https://api.example.com/v1"} disabled={busy}
                hint={preset.baseUrl ? "Leave empty to use the address shown. Change it for a proxy or a regional endpoint." : "Any address that speaks the OpenAI or Anthropic API, ending where the API starts, usually /v1."} />
            </div>
            <div className="sm:col-span-2">
              <Field id="setup-key" label="API key" value={secret} onChange={setSecret} secret placeholder={preset.vendor === "custom" ? "Leave empty if it needs none" : "Paste the key"} disabled={busy} />
            </div>
            <div className="sm:col-span-2">
              <Field id="setup-ids" label="Model IDs, only if the provider can’t list them" value={ids} onChange={setIds} placeholder="model-a, model-b" disabled={busy} />
            </div>
            <div className="sm:col-span-2"><UpstreamHeadersEditor rows={headers} onChange={setHeaders} disabled={busy} /></div>
          </div>
        )}
        <Note>
          {own
            ? "Any OpenAI-compatible address the Tokevo server can reach. If Tokevo runs in Docker, localhost means its container; use host.docker.internal or the machine’s address."
            : "Tokevo asks the provider for its models and suggests a few with their prices. You confirm before anything is saved. The key is stored encrypted and never shown again."}
        </Note>
        {problem ? <Problem>{problem}</Problem> : null}
        <div className="flex flex-wrap items-center gap-3">
          <Button type="submit" size="lg" className="h-11" disabled={busy}>
            {busy ? <Loader2 className="animate-spin" aria-hidden /> : null}
            {busy ? "Checking the provider" : "Find models"}
          </Button>
          {onCancel ? <Button type="button" size="lg" variant="outline" className="h-11" disabled={busy} onClick={onCancel}>Cancel</Button> : null}
        </div>
      </form>
      <div className="flex min-h-11 items-center gap-3">
        <Switch id="setup-advanced" checked={advanced} disabled={busy} onCheckedChange={(on) => { setAdvanced(on); reset(); }} />
        <Label htmlFor="setup-advanced" className="block cursor-pointer leading-snug">
          <span className="font-semibold">Advanced</span>{" "}
          <span className="font-normal text-muted-foreground">A custom address, extra headers or model IDs</span>
        </Label>
      </div>
    </Step>
  );
}

function ProviderSelect({ value, options, disabled, onChange }: { value: string; options: typeof PROVIDER_PRESETS; disabled: boolean; onChange: (id: string) => void }) {
  return (
    <select
      id="setup-provider"
      className="h-11 w-full min-w-0 rounded-md border border-input bg-card px-3 text-base outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50 md:text-sm"
      value={value}
      disabled={disabled}
      onChange={(event) => onChange(event.target.value)}
    >
      {value ? null : <option value="" disabled>Choose a provider</option>}
      {options.map((option) => <option key={option.id} value={option.id}>{option.label}</option>)}
    </select>
  );
}

function Field({ id, label, value, onChange, placeholder, disabled, secret, hint }: {
  id: string; label: string; value: string; onChange: (value: string) => void; placeholder?: string; disabled?: boolean; secret?: boolean; hint?: string;
}) {
  return (
    <div className="space-y-1.5">
      <Label htmlFor={id}>{label}</Label>
      <Input
        id={id}
        type={secret ? "password" : "text"}
        // "new-password" keeps password managers from filling a sign-in here.
        autoComplete={secret ? "new-password" : "off"}
        spellCheck={false}
        value={value}
        placeholder={placeholder}
        disabled={disabled}
        aria-describedby={hint ? `${id}-hint` : undefined}
        onChange={(event) => onChange(event.target.value)}
        className={FIELD}
      />
      {hint ? <p id={`${id}-hint`} className="text-xs text-muted-foreground">{hint}</p> : null}
    </div>
  );
}

function PriceList({ draft, label, rows: initial, existing, onBack, onSaved }: {
  draft: ProviderDraft; label: string; rows: Row[]; existing?: ExistingProvider; onBack: () => void; onSaved: () => Promise<void>;
}) {
  const [rows, setRows] = useState(initial);
  const [query, setQuery] = useState("");
  const [shown, setShown] = useState(PAGE);
  const [saving, setSaving] = useState<number | null>(null);
  const [problem, setProblem] = useState<string | null>(null);

  const change = (id: string, patch: Partial<Row>) => setRows((all) => all.map((row) => (row.model.id === id ? { ...row, ...patch } : row)));
  const matches = useMemo(() => {
    const words = query.toLowerCase().split(/\s+/).filter(Boolean);
    return rows.filter((row) => words.every((word) => `${row.model.id} ${row.model.name}`.toLowerCase().includes(word)));
  }, [rows, query]);
  const chosen = rows.filter((row) => row.on);
  const unpriced = chosen.filter((row) => microPer1K(row.input) === null || microPer1K(row.output) === null);
  const busy = saving !== null;
  const guessed = rows.some((row) => row.model.priceSource === "public_list");
  const known = rows.filter((row) => row.model.lines).length;

  async function save() {
    if (busy || chosen.length === 0 || unpriced.length > 0) return;
    setSaving(0);
    setProblem(null);
    try {
      await saveModels(draft, chosen.map((row) => ({
        id: row.model.id,
        lines: priceLines(row.model.lines, microPer1K(row.input) ?? 0, microPer1K(row.output) ?? 0),
      })), setSaving);
      await onSaved();
    } catch (failure) {
      setProblem(`${providerProblem(failure instanceof Error ? failure.message : "Saving did not finish.")} What was saved so far is kept; saving again continues from there.`);
      setSaving(null);
    }
  }

  const status = busy
    ? `Saving ${Math.min(saving + 1, chosen.length)} of ${chosen.length}…`
    : chosen.length === 0
      ? "Tick at least one model."
      : unpriced.length > 0
        ? `${count(unpriced.length)} still need${unpriced.length === 1 ? "s" : ""} a price.`
        : "Tokevo counts spending and limits with these prices. You can change them later.";

  return (
    <Step id="models" title="Choose models and check prices" state="Check the prices">
      <p className="max-w-prose text-sm leading-relaxed">
        <strong className="font-semibold">{label} works. {count(rows.length)} found.</strong>{" "}
        {known === 0
          ? "It does not report prices, so enter what you pay."
          : guessed
            ? "Prices come from a public price list. Check them against what you pay."
            : known < rows.length ? "Enter a price where there is none." : rows.some((row) => row.model.priceSource === "current") ? "Models you already use keep their current price." : "The prices are the provider’s own."}
        {existing ? ` ${existing.name} is already connected: saving adds these models${draft.apiKey ? " and replaces its key" : ""}.` : ""}
      </p>
      {rows.length > 8 ? (
        <div className="relative">
          <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden />
          <Input aria-label="Search models" type="search" value={query} placeholder={`Search ${count(rows.length)}`} disabled={busy}
            onChange={(event) => { setQuery(event.target.value); setShown(PAGE); }} className={`${FIELD} pl-9`} />
        </div>
      ) : null}
      <ul className="max-h-[32rem] divide-y overflow-y-auto border-y" aria-label="Models" tabIndex={rows.length > 8 ? 0 : undefined}>
        {matches.slice(0, shown).map((row) => <PriceRow key={row.model.id} row={row} disabled={busy} onChange={(patch) => change(row.model.id, patch)} />)}
        {matches.length === 0 ? <li className="py-4 text-sm text-muted-foreground">No model matches “{query}”.</li> : null}
        {matches.length > shown ? <li className="py-3"><Button variant="ghost" onClick={() => setShown((n) => n + PAGE)}>Show more ({matches.length - shown})</Button></li> : null}
      </ul>
      {problem ? <Problem>{problem}</Problem> : null}
      <div className="flex flex-wrap items-center gap-3">
        <Button size="lg" className="h-11" disabled={busy || chosen.length === 0 || unpriced.length > 0} onClick={() => void save()}>
          {busy ? <Loader2 className="animate-spin" aria-hidden /> : null}
          {busy ? "Saving" : chosen.length === 0 ? "Use models" : `Use ${count(chosen.length)}`}
        </Button>
        <Button size="lg" variant="outline" className="h-11" disabled={busy} onClick={onBack}>Change provider</Button>
      </div>
      <p role="status" className="text-sm text-muted-foreground">{status}</p>
    </Step>
  );
}

function PriceRow({ row, disabled, onChange }: { row: Row; disabled: boolean; onChange: (patch: Partial<Row>) => void }) {
  const { model, on } = row;
  const id = `setup-model-${model.id}`;
  const bad = { input: on && microPer1K(row.input) === null, output: on && microPer1K(row.output) === null };
  const original = typedPrice(model.lines);
  const edited = row.input !== original.input || row.output !== original.output;
  const note = bad.input || bad.output
    ? row.input || row.output ? "Enter dollars per 1M tokens, with at most 3 decimals" : "No price found. Enter one, or leave this model out"
    : model.priceSource === "none" || edited ? "Your price" : model.priceSource === "current" ? "Current price" : model.priceSource === "provider" ? "Provider’s price" : "Public list price";
  const priceField = (side: "input" | "output", title: string) => (
    <label className="block text-xs text-muted-foreground">
      <span aria-hidden className="mb-1 block">{title}, $ per 1M</span>
      <Input
        aria-label={`${title} price for ${model.id}, dollars per 1M tokens`}
        inputMode="decimal"
        value={row[side]}
        placeholder="0.00"
        disabled={disabled}
        aria-invalid={bad[side]}
        aria-describedby={`${id}-note`}
        onChange={(event) => onChange({ [side]: event.target.value, on: true })}
        className="h-10 w-28 bg-card text-base tabular-nums text-foreground md:text-sm"
      />
    </label>
  );
  return (
    <li className="flex flex-wrap items-center gap-x-4 gap-y-2 px-1 py-3">
      <div className="flex min-w-0 flex-1 basis-56 items-center gap-3">
        <Checkbox id={id} checked={on} disabled={disabled} onCheckedChange={(value) => onChange({ on: value === true })} className="size-5" />
        <label htmlFor={id} className="min-w-0 cursor-pointer py-1">
          <span className="block break-all text-sm font-medium">{model.id}</span>
          <span id={`${id}-note`} className={`block text-xs ${bad.input || bad.output ? "text-destructive" : "text-muted-foreground"}`}>{!on && model.priceSource === "none" && !row.input ? "No price found" : note}</span>
        </label>
      </div>
      <div className="flex gap-2 pl-8 sm:pl-0">{priceField("input", "Input")}{priceField("output", "Output")}</div>
    </li>
  );
}
