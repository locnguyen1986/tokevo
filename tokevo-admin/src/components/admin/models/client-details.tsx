import { useCallback, useEffect, useRef, useState } from "react";
import { Loader2, Pencil } from "lucide-react";
import {
  Button,
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
  Checkbox,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Input,
  Label,
  Textarea,
} from "@tokevo/ui";

import { modelCatalogService } from "@/services/admin-service";
import { errorText } from "./catalog-model";
import {
  DEFAULT_PARAMETERS,
  INPUT_MODALITIES,
  INSTRUCT_TYPES,
  OUTPUT_MODALITIES,
  PARAMETER_NAMES,
  TOKENIZERS,
  clientDetailsDraft,
  clientDetailsPatch,
  type ClientDetailsDraft,
} from "./client-details-model";

/**
 * What a client reads about a model beyond its name and capabilities: kinds of
 * input and output, accepted parameters, tags. Nothing here changes whether the
 * model is served or what it costs.
 */
export function ClientDetailsCard({ publicId }: { publicId: string }) {
  const [catalog, setCatalog] = useState<ModelCatalog | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [editing, setEditing] = useState(false);
  const request = useRef(0);

  const load = useCallback(() => {
    const id = ++request.current;
    modelCatalogService.getModelCatalog(publicId).then(
      (next) => {
        if (id !== request.current) return;
        setCatalog(next);
        setError(null);
      },
      (err) => {
        if (id === request.current) setError(errorText(err, "Failed to load the details"));
      },
    );
  }, [publicId]);

  useEffect(() => {
    load();
    return () => {
      request.current++;
    };
  }, [load]);

  const details = catalog ? clientDetailsDraft(catalog) : null;
  const rows: [string, string][] = details
    ? [
        ["Input", details.input_modalities.join(", ")],
        ["Output", details.output_modalities.join(", ")],
        ["Parameters", details.param_names.join(", ")],
        ["Tokenizer", details.tokenizer],
        ["Instruct type", details.instruct_type],
        ["Tags", details.tags],
        ["Notes", details.notes],
      ]
    : [];

  return (
    <Card>
      <CardHeader>
        <CardTitle className="text-base">Details for clients</CardTitle>
        <CardDescription>
          What clients read about this model. It does not change whether the model is served or what it costs.
        </CardDescription>
      </CardHeader>
      <CardContent className="flex flex-wrap items-start justify-between gap-3 text-sm">
        {error ? (
          <span className="flex items-center gap-2 text-destructive" role="alert">
            {error}
            <Button variant="outline" size="sm" onClick={load}>
              Retry
            </Button>
          </span>
        ) : !details ? (
          <Loader2 className="h-4 w-4 animate-spin text-muted-foreground" aria-label="Loading details for clients" />
        ) : (
          <dl className="grid min-w-0 flex-1 grid-cols-[auto_1fr] gap-x-4 gap-y-1">
            {details.experimental && (
              <>
                <dt className="text-muted-foreground">Status</dt>
                <dd>Experimental</dd>
              </>
            )}
            {rows.map(([label, value]) => (
              <div key={label} className="contents">
                <dt className="text-muted-foreground">{label}</dt>
                <dd className="break-words">{value || "—"}</dd>
              </div>
            ))}
          </dl>
        )}
        <Button variant="outline" size="sm" disabled={!catalog || error !== null} onClick={() => setEditing(true)}>
          <Pencil className="mr-2 h-4 w-4" />
          Edit details
        </Button>
      </CardContent>
      {editing && catalog && (
        <ClientDetailsDialog
          catalog={catalog}
          onClose={() => setEditing(false)}
          onSaved={(next) => {
            request.current++;
            setCatalog(next);
          }}
        />
      )}
    </Card>
  );
}

function ClientDetailsDialog({
  catalog,
  onClose,
  onSaved,
}: {
  catalog: ModelCatalog;
  onClose: () => void;
  onSaved: (catalog: ModelCatalog) => void;
}) {
  const [draft, setDraft] = useState<ClientDetailsDraft>(() => clientDetailsDraft(catalog));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const { patch, errors } = clientDetailsPatch(catalog, draft);
  const unchanged = Object.keys(patch).length === 0;

  const set = <K extends keyof ClientDetailsDraft>(key: K, value: ClientDetailsDraft[K]) =>
    setDraft((prev) => ({ ...prev, [key]: value }));
  const toggle = (key: "input_modalities" | "output_modalities" | "param_names", name: string) =>
    set(key, draft[key].includes(name) ? draft[key].filter((v) => v !== name) : [...draft[key], name]);

  async function save() {
    setBusy(true);
    setError(null);
    try {
      onSaved(await modelCatalogService.updateModelCatalog(catalog.public_id, patch));
      onClose();
    } catch (err) {
      setError(errorText(err));
      setBusy(false);
    }
  }

  const choices = (legend: string, key: "input_modalities" | "output_modalities" | "param_names", known: string[]) => (
    <fieldset className="grid gap-2">
      <legend className="mb-1 text-sm font-medium">{legend}</legend>
      <div className="grid grid-cols-2 gap-2 sm:grid-cols-3">
        {[...known, ...draft[key].filter((v) => !known.includes(v))].map((name) => (
          <label key={name} className="flex items-center gap-2 text-sm">
            <Checkbox checked={draft[key].includes(name)} onCheckedChange={() => toggle(key, name)} />
            {name}
          </label>
        ))}
      </div>
    </fieldset>
  );
  const text = (key: "modality" | "tokenizer" | "instruct_type" | "tags", label: string, options?: string[]) => (
    <div className="grid gap-1.5">
      <Label htmlFor={`details-${key}`}>{label}</Label>
      <Input
        id={`details-${key}`}
        value={draft[key]}
        list={options ? `details-${key}-options` : undefined}
        onChange={(e) => set(key, e.target.value)}
      />
      {options && (
        <datalist id={`details-${key}-options`}>
          {options.map((o) => (
            <option key={o} value={o} />
          ))}
        </datalist>
      )}
    </div>
  );

  return (
    <Dialog open onOpenChange={(open) => !open && !busy && onClose()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>Details of {catalog.public_id}</DialogTitle>
          <DialogDescription>Once saved, a provider sync no longer overwrites this model's details.</DialogDescription>
        </DialogHeader>
        <div className="grid gap-5">
          <label className="flex items-center gap-2 text-sm">
            <Checkbox checked={draft.experimental} onCheckedChange={(c) => set("experimental", c === true)} />
            Experimental
          </label>
          {choices("Input", "input_modalities", INPUT_MODALITIES)}
          {choices("Output", "output_modalities", OUTPUT_MODALITIES)}
          <div className="grid gap-4 sm:grid-cols-3">
            {text("modality", "Modality")}
            {text("tokenizer", "Tokenizer", TOKENIZERS)}
            {text("instruct_type", "Instruct type", INSTRUCT_TYPES)}
          </div>
          {choices("Supported parameters", "param_names", PARAMETER_NAMES)}
          <fieldset className="grid gap-2">
            <legend className="mb-1 text-sm font-medium">Default values</legend>
            <div className="grid gap-4 sm:grid-cols-3">
              {DEFAULT_PARAMETERS.map((name) => (
                <div key={name} className="grid gap-1.5">
                  <Label htmlFor={`details-default-${name}`}>{name}</Label>
                  <Input
                    id={`details-default-${name}`}
                    inputMode="decimal"
                    value={draft.defaults[name] ?? ""}
                    onChange={(e) => set("defaults", { ...draft.defaults, [name]: e.target.value })}
                  />
                </div>
              ))}
            </div>
          </fieldset>
          {text("tags", "Tags, separated by commas")}
          <div className="grid gap-1.5">
            <Label htmlFor="details-notes">Notes</Label>
            <Textarea id="details-notes" rows={2} value={draft.notes} onChange={(e) => set("notes", e.target.value)} />
          </div>
        </div>
        {errors.length > 0 && (
          <ul className="list-disc pl-5 text-sm text-destructive">
            {errors.map((e) => (
              <li key={e}>{e}</li>
            ))}
          </ul>
        )}
        {error && (
          <p className="text-sm text-destructive" role="alert">
            {error}
          </p>
        )}
        <DialogFooter>
          <Button variant="outline" onClick={onClose} disabled={busy}>
            Cancel
          </Button>
          <Button onClick={() => void save()} disabled={busy || unchanged || errors.length > 0}>
            {busy && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
            Save
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
