import { useState } from "react";
import { Link } from "@tanstack/react-router";
import { Loader2 } from "lucide-react";
import { Button, Input, Label, Switch } from "@tokevo/ui";
import { PROVIDERS_HREF } from "@/components/workspace/nav-model";
import { UpstreamHeadersEditor } from "@/components/providers/upstream-headers-editor";
import { headersFromRows, upstreamHeadersError, type UpstreamHeaderRow } from "@/components/providers/upstream-headers";
import { findModels, findMoreModels, type ProviderDraft } from "@/services/provider-setup-service";
import { FinishPanel, type SetupOutcome } from "./finish-panel";
import { PriceList, rowsOf, type FoundProvider } from "./price-list";
import { PROVIDER_PRESETS, normalizeAddress, parseModelIds, presetOf, presetOfKey, providerProblem } from "./setup-model";
import { Choice, FIELD, Note, Problem, Step, count } from "./setup-ui";

export interface CatalogModel {
  id: string;
  model_display_name?: string;
}

export interface InsightsChoice {
  organizationId: number;
  personal: boolean;
}

export function ModelsStep({ catalog, demoOnly, canAdd, canBringKeys, insights, onSaved }: {
  catalog: CatalogModel[] | null;
  demoOnly: boolean;
  canAdd: boolean;
  canBringKeys: boolean;
  insights: InsightsChoice | null;
  onSaved: () => Promise<void>;
}) {
  const [adding, setAdding] = useState(false);
  const [more, setMore] = useState<FoundProvider[] | null>(null);
  const [outcome, setOutcome] = useState<SetupOutcome | null>(null);
  const [checking, setChecking] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const ready = catalog !== null && catalog.length > 0 && !demoOnly;

  async function finished(result: SetupOutcome) {
    await onSaved();
    setOutcome(result);
    setMore(null);
    setAdding(false);
  }

  async function checkAll() {
    setChecking(true);
    setProblem(null);
    try {
      const { found, failed } = await findMoreModels();
      if (found.length === 0) {
        setProblem(failed.length > 0 ? `${failed.join(", ")} did not answer. Try again, or check its key in the platform console.` : "There is no model provider to check.");
        return;
      }
      setMore(found.map(({ existing, models }) => {
        const inUse = models.filter((model) => model.priceSource === "current");
        const free = inUse.length > 0 && inUse.every((model) => model.lines?.every((line) => line.amount_micro_usd === 0));
        return { source: { existing }, label: existing.name, rows: rowsOf(models, { free }) };
      }));
      setOutcome(null);
    } catch (failure) {
      setProblem(providerProblem(failure instanceof Error ? failure.message : "The providers could not be checked."));
    } finally {
      setChecking(false);
    }
  }

  if (catalog === null) {
    return <Step id="models" title="Models" state=""><p role="status" className="text-sm text-muted-foreground">Checking which models are ready…</p></Step>;
  }
  if (more) return <PriceList found={more} insights={insights} backLabel="Cancel" onBack={() => setMore(null)} onFinished={finished} />;
  if (ready && !adding) {
    const names = catalog.slice(0, 5).map((model) => model.id).join(", ");
    return (
      <Step id="models" title="Models" state={`${count(catalog.length)} ready`}>
        {outcome ? <FinishPanel outcome={outcome} /> : (
          <p className="break-words text-sm leading-relaxed">{names}{catalog.length > 5 ? ` and ${catalog.length - 5} more` : ""}</p>
        )}
        {problem ? <Problem>{problem}</Problem> : null}
        {canAdd ? (
          <>
            <div className="flex flex-wrap gap-3">
              <Button variant="outline" size="lg" className="h-11" disabled={checking} onClick={() => void checkAll()}>
                {checking ? <Loader2 className="animate-spin" aria-hidden /> : null}{checking ? "Checking every model" : "Check for more models"}
              </Button>
              <Button variant="outline" size="lg" className="h-11" disabled={checking} onClick={() => { setOutcome(null); setAdding(true); }}>Add another provider</Button>
            </div>
            {outcome ? null : <Note>Checking looks at every model your providers offer and their prices, then sets up fallback and Insights. You confirm before anything is saved.</Note>}
          </>
        ) : null}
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
      insights={insights}
      onFinished={finished}
    />
  );
}

function AddProvider({ intro, insights, onCancel, onFinished }: {
  intro: string | null; insights: InsightsChoice | null; onCancel?: () => void; onFinished: (outcome: SetupOutcome) => Promise<void>;
}) {
  const [source, setSource] = useState<"key" | "own">("key");
  const [advanced, setAdvanced] = useState(false);
  const [presetId, setPresetId] = useState("");
  const [name, setName] = useState("");
  const [address, setAddress] = useState("");
  const [secret, setSecret] = useState("");
  const [headers, setHeaders] = useState<UpstreamHeaderRow[]>([]);
  const [ids, setIds] = useState("");
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const [found, setFound] = useState<FoundProvider | null>(null);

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
      setFound({
        source: { draft: next, existing },
        label: preset.id === "custom" && !own ? next.name : label,
        rows: rowsOf(models, { free: own, typed: next.modelIds }),
      });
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

  if (found) return <PriceList found={[found]} insights={insights} backLabel="Change provider" onBack={() => setFound(null)} onFinished={onFinished} />;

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
            : "Tokevo checks every model the provider offers and looks up the prices. You confirm once, and it sets up the rest. The key is stored encrypted and never shown again."}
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
