import { useMemo, useState } from "react";
import { Loader2, Search } from "lucide-react";
import { Button, Checkbox, Input } from "@tokevo/ui";
import { saveModels, setUpInsights, setUpRouting, type ProviderSource } from "@/services/provider-setup-service";
import type { SetupOutcome } from "./finish-panel";
import type { InsightsChoice } from "./models-step";
import { leftOutSummary, microPer1K, orderModels, priceChange, priceLines, providerProblem, startingModels, typedPrice, type FoundModel } from "./setup-model";
import { FIELD, Problem, Step, count } from "./setup-ui";

export interface Row {
  model: FoundModel;
  on: boolean;
  input: string;
  output: string;
}

export interface FoundProvider {
  source: ProviderSource;
  label: string;
  rows: Row[];
}

const PAGE = 40;

export function rowsOf(models: FoundModel[], options: { free?: boolean; typed?: string[] }): Row[] {
  const ticked = startingModels(models, options);
  return orderModels(models, ticked).map((model) => {
    const price = typedPrice(model.lines);
    const free = options.free && !model.lines;
    return { model, on: ticked.includes(model.id), input: free ? "0" : price.input, output: free ? "0" : price.output };
  });
}

const message = (failure: unknown) => providerProblem(failure instanceof Error ? failure.message : "Saving did not finish.");

function priceNote(rows: Row[]): string {
  const known = rows.filter((row) => row.model.lines).length;
  if (known === 0) return "No prices are reported, so enter what you pay.";
  if (rows.some((row) => row.model.priceSource === "public_list")) return "Prices come from a public price list. Check them against what you pay.";
  if (rows.some((row) => row.model.priceSource === "current")) return "Models you already use keep their current price.";
  return known < rows.length ? "Enter a price where there is none." : "The prices are the provider’s own.";
}

export function PriceList({ found, insights, backLabel, onBack, onFinished }: {
  found: FoundProvider[]; insights: InsightsChoice | null; backLabel: string; onBack: () => void; onFinished: (outcome: SetupOutcome) => Promise<void>;
}) {
  const [lists, setLists] = useState(() => found.map((provider) => provider.rows));
  const [query, setQuery] = useState("");
  const [shown, setShown] = useState(PAGE);
  const [stage, setStage] = useState<string | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  const [fallback, setFallback] = useState(true);
  const [withInsights, setWithInsights] = useState(insights !== null);
  const [summaries, setSummaries] = useState(insights?.personal === true);

  const all = useMemo(() => lists.flatMap((rows, provider) => rows.map((row) => ({ row, provider }))), [lists]);
  const rows = all.map((entry) => entry.row);
  const matches = useMemo(() => {
    const words = query.toLowerCase().split(/\s+/).filter(Boolean);
    return all.filter(({ row }) => words.every((word) => `${row.model.id} ${row.model.name}`.toLowerCase().includes(word)));
  }, [all, query]);
  const change = (provider: number, id: string, patch: Partial<Row>) =>
    setLists((now) => now.map((list, n) => (n === provider ? list.map((row) => (row.model.id === id ? { ...row, ...patch } : row)) : list)));
  const chosen = rows.filter((row) => row.on);
  const added = chosen.filter((row) => row.model.priceSource !== "current").length;
  const unpriced = chosen.filter((row) => microPer1K(row.input) === null || microPer1K(row.output) === null);
  const busy = stage !== null;
  const first = found[0].source;
  const labels = found.map((provider) => provider.label).join(", ");

  async function save() {
    if (busy || chosen.length === 0 || unpriced.length > 0) return;
    setProblem(null);
    const outcome: SetupOutcome = { saved: [], refused: [], unchecked: [], groups: [], insights: null, problems: [] };
    try {
      for (const [n, provider] of found.entries()) {
        const picked = lists[n].filter((row) => row.on);
        if (picked.length === 0) continue;
        const result = await saveModels(provider.source, picked.map((row) => ({
          id: row.model.id,
          inUse: row.model.priceSource === "current",
          lines: priceLines(row.model.lines, microPer1K(row.input) ?? 0, microPer1K(row.output) ?? 0),
        })), (step, done, total) => setStage(step === "testing" ? `Testing each model, ${done} of ${total} done…` : `Saving models, ${done} of ${total} done…`));
        outcome.saved.push(...result.saved);
        outcome.refused.push(...result.refused);
        outcome.unchecked.push(...result.unchecked);
      }
    } catch (failure) {
      setProblem(`${message(failure).replace(/[^.!?]$/, "$&.")}${outcome.saved.length > 0 || !/Nothing was saved/.test(String(failure)) ? " What was saved so far is kept; saving again continues from there." : ""}`);
      setStage(null);
      return;
    }
    if (fallback) {
      setStage("Setting up fallback models…");
      try {
        outcome.groups = await setUpRouting();
      } catch (failure) {
        outcome.problems.push(`Fallback models were not set up. ${message(failure)}`);
      }
    }
    if (insights && withInsights) {
      setStage("Choosing the model that writes Insights…");
      try {
        outcome.insights = await setUpInsights(insights.organizationId, summaries);
      } catch (failure) {
        outcome.problems.push(`Insights was not set up. ${message(failure)}`);
      }
    }
    await onFinished(outcome);
  }

  const status = stage ?? (chosen.length === 0
    ? "Tick at least one model."
    : unpriced.length > 0
      ? `${count(unpriced.length)} still need${unpriced.length === 1 ? "s" : ""} a price.`
      : "Tokevo counts spending and limits with these prices. You can change them later.");

  return (
    <Step id="models" title="Check the prices, then confirm" state={`${count(chosen.length)} chosen`}>
      <p className="max-w-prose text-sm leading-relaxed">
        <strong className="font-semibold">{labels} {found.length === 1 ? "works" : "work"}. {count(rows.length)} checked.</strong>{" "}
        {priceNote(rows)} {leftOutSummary(rows.map((row) => row.model))}
        {first.draft && first.existing ? ` ${first.existing.name} is already connected: saving adds these models${first.draft.apiKey ? " and replaces its key" : ""}.` : ""}
      </p>
      {rows.length > 8 ? (
        <div className="relative">
          <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden />
          <Input aria-label="Search models" type="search" value={query} placeholder={`Search ${count(rows.length)}`} disabled={busy}
            onChange={(event) => { setQuery(event.target.value); setShown(PAGE); }} className={`${FIELD} pl-9`} />
        </div>
      ) : null}
      <ul className="max-h-[32rem] divide-y overflow-y-auto border-y" aria-label="Models" tabIndex={rows.length > 8 ? 0 : undefined}>
        {matches.slice(0, shown).map(({ row, provider }) => (
          <PriceRow key={`${provider} ${row.model.id}`} row={row} name={provider} disabled={busy} onChange={(patch) => change(provider, row.model.id, patch)} />
        ))}
        {matches.length === 0 ? <li className="py-4 text-sm text-muted-foreground">No model matches “{query}”.</li> : null}
        {matches.length > shown ? <li className="py-3"><Button variant="ghost" onClick={() => setShown((n) => n + PAGE)}>Show more ({matches.length - shown})</Button></li> : null}
      </ul>
      <fieldset className="space-y-3" disabled={busy}>
        <legend className="mb-3 text-sm font-semibold">Also set up</legend>
        <Extra id="fallback" on={fallback} onChange={setFallback} title="Fallback models">
          <code>tokevo/best</code> and <code>tokevo/fast</code> move to the next model when one is busy or down.
        </Extra>
        {insights ? (
          <Extra id="insights" on={withInsights} onChange={(on) => { setWithInsights(on); if (!on) setSummaries(false); }} title="Insights">
            Administrators see who is working, on what tool and at what cost. The cheapest model that can write becomes its writer.
          </Extra>
        ) : null}
        {insights && withInsights ? (
          <Extra id="summaries" on={summaries} onChange={setSummaries} title="Prompt summaries">
            The writer turns what people type into short summaries. The text itself is deleted afterwards.
          </Extra>
        ) : null}
      </fieldset>
      {problem ? <Problem>{problem}</Problem> : null}
      <div className="flex flex-wrap items-center gap-3">
        <Button size="lg" className="h-11" disabled={busy || chosen.length === 0 || unpriced.length > 0} onClick={() => void save()}>
          {busy ? <Loader2 className="animate-spin" aria-hidden /> : null}
          {busy ? "Setting up" : added > 0 ? `Set up ${count(added)}` : "Save"}
        </Button>
        <Button size="lg" variant="outline" className="h-11" disabled={busy} onClick={onBack}>{backLabel}</Button>
      </div>
      <p role="status" className="text-sm text-muted-foreground">{status}</p>
    </Step>
  );
}

function Extra({ id, on, onChange, title, children }: { id: string; on: boolean; onChange: (on: boolean) => void; title: string; children: React.ReactNode }) {
  return (
    <div className="flex items-start gap-3 px-1">
      <Checkbox id={`setup-extra-${id}`} checked={on} onCheckedChange={(value) => onChange(value === true)} aria-describedby={`setup-extra-${id}-about`} className="mt-0.5 size-5" />
      <div className="min-w-0 text-sm leading-relaxed">
        <label htmlFor={`setup-extra-${id}`} className="cursor-pointer font-medium">{title}</label>
        <p id={`setup-extra-${id}-about`} className="max-w-prose text-muted-foreground">{children}</p>
      </div>
    </div>
  );
}

function PriceRow({ row, name, disabled, onChange }: { row: Row; name: number; disabled: boolean; onChange: (patch: Partial<Row>) => void }) {
  const { model, on } = row;
  const id = `setup-model-${name}-${model.id}`;
  const bad = { input: on && microPer1K(row.input) === null, output: on && microPer1K(row.output) === null };
  const original = typedPrice(model.lines);
  const edited = row.input !== original.input || row.output !== original.output;
  const listed = priceChange(model);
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
        {listed && !edited ? (
          <Button type="button" variant="link" size="sm" className="h-auto min-h-8 whitespace-normal px-0 text-left text-xs" disabled={disabled}
            aria-label={`Use the listed price for ${model.id}: $${listed.input} and $${listed.output}`} onClick={() => onChange(listed)}>
            Now listed at ${listed.input} and ${listed.output}. Use it
          </Button>
        ) : null}
      </div>
      <div className="flex gap-2 pl-8 sm:pl-0">{priceField("input", "Input")}{priceField("output", "Output")}</div>
    </li>
  );
}
