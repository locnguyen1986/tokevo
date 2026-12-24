import { useState } from "react";
import { ArrowDown, ArrowUp, Plus, Trash2 } from "lucide-react";
import {
  Badge,
  Button,
  Input,
  Label,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@tokevo/ui";
import type { ModelRouterRule, ModelRouterRuleWhen } from "@/services/model-router-service";
import { parseModels, parseWords } from "./policy-fields";
import { API_LABEL, RULE_MODE_LABEL, ruleCondition } from "./rule-text";

const MODELS = "__models__";
const APIS = Object.keys(API_LABEL);

export interface TeamChoice {
  id: number;
  name: string;
}

interface PolicyRulesProps {
  rules: ModelRouterRule[];
  tiers: string[];
  tasks: string[];
  teams: TeamChoice[];
  onChange: (rules: ModelRouterRule[]) => void;
}

export function PolicyRules({ rules, tiers, tasks, teams, onChange }: PolicyRulesProps) {
  const update = (index: number, rule: ModelRouterRule) => onChange(rules.map((r, i) => (i === index ? rule : r)));
  const move = (index: number, delta: number) => {
    const next = [...rules];
    [next[index], next[index + delta]] = [next[index + delta], next[index]];
    onChange(next);
  };
  const add = () => {
    const taken = new Set(rules.map((r) => r.name));
    let n = rules.length + 1;
    while (taken.has(`rule-${n}`)) n += 1;
    onChange([...rules, { name: `rule-${n}`, mode: "shadow", when: {}, use: { tier: tiers[0] ?? "" } }]);
  };
  return (
    <div className="space-y-3 rounded-md border p-3" data-testid="router-rules">
      <div className="flex items-center justify-between gap-3">
        <div>
          <h4 className="text-sm font-medium">Rules</h4>
          <p className="text-xs text-muted-foreground">
            Tried in order before the classifier decides. The first live rule that matches sends the request to its tier
            or models. Start in shadow: it only records what the rule would choose and cost.
          </p>
        </div>
        <Button variant="outline" size="sm" onClick={add} disabled={rules.length >= 20}>
          <Plus className="w-4 h-4 mr-1" />
          Rule
        </Button>
      </div>
      {rules.map((rule, i) => (
        <RuleCard
          key={i}
          index={i}
          last={i === rules.length - 1}
          rule={rule}
          tiers={tiers}
          tasks={tasks}
          teams={teams}
          onChange={(next) => update(i, next)}
          onMove={(delta) => move(i, delta)}
          onRemove={() => onChange(rules.filter((_, j) => j !== i))}
        />
      ))}
    </div>
  );
}

interface RuleCardProps {
  index: number;
  last: boolean;
  rule: ModelRouterRule;
  tiers: string[];
  tasks: string[];
  teams: TeamChoice[];
  onChange: (rule: ModelRouterRule) => void;
  onMove: (delta: number) => void;
  onRemove: () => void;
}

function RuleCard({ index, last, rule, tiers, tasks, teams, onChange, onMove, onRemove }: RuleCardProps) {
  const label = `Rule ${index + 1}`;
  const when = (patch: Partial<ModelRouterRuleWhen>) => onChange({ ...rule, when: { ...rule.when, ...patch } });
  const useModels = rule.use.models !== undefined;
  return (
    <div className="space-y-3 rounded-md border p-3" data-testid={`router-rule-${index}`}>
      <div className="flex flex-wrap items-center gap-2">
        <Input
          aria-label={`${label} name`}
          className="h-8 w-44 font-mono text-sm"
          value={rule.name}
          onChange={(e) => onChange({ ...rule, name: e.target.value })}
        />
        <Select
          value={rule.mode}
          onValueChange={(mode) =>
            onChange({ ...rule, mode: mode as ModelRouterRule["mode"], percent: mode === "canary" ? (rule.percent ?? 10) : undefined })
          }
        >
          <SelectTrigger className="h-8 w-52 text-sm" aria-label={`${label} mode`}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {Object.entries(RULE_MODE_LABEL).map(([mode, text]) => (
              <SelectItem key={mode} value={mode}>
                {text}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        {rule.mode === "canary" && (
          <span className="flex items-center gap-1 text-sm">
            <Input
              aria-label={`${label} percent`}
              type="number"
              min="1"
              max="99"
              className="h-8 w-20"
              value={rule.percent ?? ""}
              onChange={(e) => onChange({ ...rule, percent: whole(e.target.value) })}
            />
            % of conversations
          </span>
        )}
        <div className="ml-auto flex gap-1">
          <Button variant="ghost" size="icon" aria-label={`Move ${label} up`} onClick={() => onMove(-1)} disabled={index === 0}>
            <ArrowUp className="w-4 h-4" />
          </Button>
          <Button variant="ghost" size="icon" aria-label={`Move ${label} down`} onClick={() => onMove(1)} disabled={last}>
            <ArrowDown className="w-4 h-4" />
          </Button>
          <Button variant="ghost" size="icon" aria-label={`Remove ${label}`} onClick={onRemove}>
            <Trash2 className="w-4 h-4" />
          </Button>
        </div>
      </div>
      <div className="grid gap-3 sm:grid-cols-2">
        <WordsField
          id={`rule-${index}-tags`}
          label="Tags (any of; end with * to match a prefix)"
          placeholder="job:nightly, job:*"
          values={rule.when.tag}
          parse={parseWords}
          onChange={(tag) => when({ tag })}
        />
        <div className="space-y-1.5">
          <Label>Tools offered</Label>
          <Select
            value={rule.when.tools === undefined ? "any" : rule.when.tools ? "yes" : "no"}
            onValueChange={(v) => when({ tools: v === "any" ? undefined : v === "yes" })}
          >
            <SelectTrigger aria-label={`${label} tools`}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="any">With or without tools</SelectItem>
              <SelectItem value="yes">Only with tools</SelectItem>
              <SelectItem value="no">Only without tools</SelectItem>
            </SelectContent>
          </Select>
        </div>
        <div className="space-y-1.5 sm:col-span-2">
          <Label htmlFor={`rule-${index}-min`}>Input tokens, estimated (blank for any size)</Label>
          <div className="flex items-center gap-2 text-sm">
            <Input
              id={`rule-${index}-min`}
              aria-label={`${label} at least tokens`}
              type="number"
              min="0"
              placeholder="at least"
              value={rule.when.min_input_tokens ?? ""}
              onChange={(e) => when({ min_input_tokens: whole(e.target.value) })}
            />
            to
            <Input
              aria-label={`${label} at most tokens`}
              type="number"
              min="0"
              placeholder="at most"
              value={rule.when.max_input_tokens ?? ""}
              onChange={(e) => when({ max_input_tokens: whole(e.target.value) })}
            />
          </div>
        </div>
      </div>
      <Chips label="API" options={APIS.map((id) => ({ id, name: API_LABEL[id] }))} chosen={rule.when.api} onChange={(api) => when({ api })} />
      <Chips label="Difficulty" options={tiers.map((id) => ({ id, name: id }))} chosen={rule.when.tier} onChange={(tier) => when({ tier })} />
      {tasks.length > 0 && (
        <Chips label="Kind of work" options={tasks.map((id) => ({ id, name: id }))} chosen={rule.when.task} onChange={(task) => when({ task })} />
      )}
      {(teams.length > 0 || rule.when.team) && (
        <Chips label="Team" options={teamOptions(teams, rule.when.team)} chosen={rule.when.team} onChange={(team) => when({ team })} />
      )}
      <div className="grid gap-3 sm:grid-cols-2">
        <div className="space-y-1.5">
          <Label>Send to</Label>
          <Select
            value={useModels ? MODELS : (rule.use.tier ?? "")}
            onValueChange={(v) => onChange({ ...rule, use: v === MODELS ? { models: [] } : { tier: v } })}
          >
            <SelectTrigger aria-label={`${label} sends to`}>
              <SelectValue placeholder="Choose a tier" />
            </SelectTrigger>
            <SelectContent>
              {tiers.map((t) => (
                <SelectItem key={t} value={t}>
                  {t} tier
                </SelectItem>
              ))}
              <SelectItem value={MODELS}>These models, in order</SelectItem>
            </SelectContent>
          </Select>
        </div>
        {useModels && (
          <WordsField
            id={`rule-${index}-models`}
            label="Models of the tiers below"
            placeholder="vendor/model, vendor/other-model"
            values={rule.use.models}
            parse={parseModels}
            onChange={(models) => onChange({ ...rule, use: { models: models ?? [] } })}
          />
        )}
      </div>
      <p className="text-xs text-muted-foreground">Matches {ruleCondition(rule.when, teams)}.</p>
    </div>
  );
}

function whole(text: string): number | undefined {
  const value = Number(text);
  return text.trim() === "" || !Number.isInteger(value) || value < 0 ? undefined : value;
}

function teamOptions(teams: TeamChoice[], chosen: number[] | undefined): { id: number; name: string }[] {
  const known = new Set(teams.map((t) => t.id));
  return [...teams, ...(chosen ?? []).filter((id) => !known.has(id)).map((id) => ({ id, name: `team ${id}` }))];
}

function WordsField({
  id,
  label,
  placeholder,
  values,
  parse,
  onChange,
}: {
  id: string;
  label: string;
  placeholder: string;
  values: string[] | undefined;
  parse: (text: string) => string[];
  onChange: (values: string[] | undefined) => void;
}) {
  const [text, setText] = useState((values ?? []).join(", "));
  return (
    <div className="space-y-1.5">
      <Label htmlFor={id}>{label}</Label>
      <Input
        id={id}
        className="font-mono text-sm"
        value={text}
        placeholder={placeholder}
        onChange={(e) => {
          setText(e.target.value);
          const next = parse(e.target.value);
          onChange(next.length > 0 ? next : undefined);
        }}
      />
    </div>
  );
}

function Chips<T extends string | number>({
  label,
  options,
  chosen,
  onChange,
}: {
  label: string;
  options: { id: T; name: string }[];
  chosen: T[] | undefined;
  onChange: (chosen: T[] | undefined) => void;
}) {
  const toggle = (id: T) => {
    const next = chosen?.includes(id) ? chosen.filter((c) => c !== id) : [...(chosen ?? []), id];
    onChange(next.length > 0 ? next : undefined);
  };
  return (
    <div className="flex flex-wrap items-center gap-1.5" role="group" aria-label={label}>
      <span className="w-24 text-xs text-muted-foreground">{label}</span>
      {options.map(({ id, name }) => (
        <button key={id} type="button" aria-pressed={chosen?.includes(id) ?? false} onClick={() => toggle(id)}>
          <Badge variant={chosen?.includes(id) ? "default" : "outline"}>{name}</Badge>
        </button>
      ))}
      {!chosen && <span className="text-xs text-muted-foreground">any</span>}
    </div>
  );
}

export function RuleSummary({ rules }: { rules: ModelRouterRule[] }) {
  if (rules.length === 0) return null;
  return (
    <ol className="space-y-1.5" aria-label="Rules" data-testid="policy-rules">
      {rules.map((r) => (
        <li key={r.name} className="flex flex-wrap items-center gap-2 rounded-md border px-2.5 py-1.5 text-xs">
          <span className="font-mono font-semibold">{r.name}</span>
          <Badge variant={r.mode === "on" ? "default" : "secondary"}>{r.mode === "canary" ? `canary ${r.percent}%` : r.mode}</Badge>
          <span className="text-muted-foreground">
            {ruleCondition(r.when, [])} → <span className="font-mono">{r.use.tier ? `${r.use.tier} tier` : r.use.models?.join(" → ")}</span>
          </span>
        </li>
      ))}
    </ol>
  );
}
