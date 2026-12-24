import { useCallback, useEffect, useState } from "react";
import { ArrowLeft, FlaskConical, Loader2, RefreshCw, Trash2 } from "lucide-react";
import {
  Alert,
  AlertDescription,
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  Badge,
  Button,
  PageHeader,
  SectionCard,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  toast,
} from "@tokevo/ui";
import { ApiError } from "@tokevo/session/api-client";
import { evalsService, type EvalOutcome, type EvalRun } from "@/services/evals-service";
import { bestCandidates, candidateName, costText, percent, previousRun, scoreChange, scoreOf, usd } from "./eval-summary";

const EXAMPLE = "tokevo admin eval evals.yaml --model tokevo/auto --save";

function errorMessage(err: unknown, fallback: string): string {
  if (err instanceof ApiError && err.message && err.message !== "Unknown error") return err.message;
  return fallback;
}

const when = (iso: string) => new Date(iso).toLocaleString();

function Change({ value }: { value: number | undefined }) {
  if (value === undefined || value === 0) return null;
  const points = `${value > 0 ? "+" : "−"}${percent(Math.abs(value))}`;
  return <span className={value > 0 ? "text-success" : "text-destructive"}> {points}</span>;
}

function OutcomeCell({ outcome, routed }: { outcome: EvalOutcome; routed: boolean }) {
  const variant = outcome.status === "pass" ? "secondary" : "destructive";
  return (
    <div className="space-y-1">
      <Badge variant={variant}>{outcome.status}</Badge>
      {outcome.reason && <div className="text-xs text-muted-foreground">{outcome.reason}</div>}
      {routed && outcome.model && <div className="font-mono text-xs text-muted-foreground">{outcome.model}</div>}
      <div className="text-xs text-muted-foreground tabular-nums">
        {usd(outcome.cost_usd)}, {outcome.duration_ms} ms
      </div>
    </div>
  );
}

function RunDetail({ run, runs }: { run: EvalRun; runs: EvalRun[] }) {
  const previous = previousRun(runs, run);
  const best = bestCandidates(run);
  return (
    <div className="space-y-6">
      <SectionCard
        title="Score and cost"
        description={
          previous
            ? `Changes are against the run of ${when(previous.created_at)}, with the same cases.`
            : "This is the first saved run with exactly these cases."
        }
      >
        <Table data-testid="eval-candidates">
          <TableHeader>
            <TableRow>
              <TableHead>Model</TableHead>
              <TableHead className="text-right">Passed</TableHead>
              <TableHead className="text-right">Failed</TableHead>
              <TableHead className="text-right">Errors</TableHead>
              <TableHead className="text-right">Cost</TableHead>
              <TableHead className="text-right">Median time</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {run.candidates.map((c, i) => (
              <TableRow key={candidateName(c)}>
                <TableCell>
                  <span className="font-mono text-sm">{candidateName(c)}</span>
                  {best.includes(i) && run.candidates.length > 1 && (
                    <Badge variant="outline" className="ml-2">
                      Best score at the lowest cost
                    </Badge>
                  )}
                </TableCell>
                <TableCell className="text-right tabular-nums">
                  {c.passed} of {run.cases} ({percent(scoreOf(run, c))})
                  <Change value={scoreChange(run, c, previous)} />
                </TableCell>
                <TableCell className="text-right tabular-nums">{c.failed}</TableCell>
                <TableCell className="text-right tabular-nums">{c.errors}</TableCell>
                <TableCell className="text-right tabular-nums">{costText(c)}</TableCell>
                <TableCell className="text-right tabular-nums">{c.median_ms} ms</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
        {run.judge_model && (
          <p className="mt-3 text-xs text-muted-foreground">
            Judged by <span className="font-mono">{run.judge_model}</span>, which cost another {usd(run.judge_cost_usd)}. A
            judge is a model too: read a few of its verdicts before you rely on them.
          </p>
        )}
      </SectionCard>
      <SectionCard title="Cases" description="Prompts and answers are not kept here. The command prints the answer of each case that failed.">
        <div className="overflow-x-auto">
          <Table data-testid="eval-cases">
            <TableHeader>
              <TableRow>
                <TableHead>Case</TableHead>
                {run.candidates.map((c) => (
                  <TableHead key={candidateName(c)} className="font-mono">
                    {candidateName(c)}
                  </TableHead>
                ))}
              </TableRow>
            </TableHeader>
            <TableBody>
              {(run.results ?? []).map((r) => (
                <TableRow key={r.case}>
                  <TableCell className="align-top">
                    <div className="font-medium">{r.case}</div>
                    {(r.tier || r.task) && (
                      <div className="text-xs text-muted-foreground">
                        Classified as {[r.tier, r.task].filter(Boolean).join(", ")}
                      </div>
                    )}
                  </TableCell>
                  {r.outcomes.map((o, i) => (
                    <TableCell key={candidateName(run.candidates[i])} className="align-top">
                      <OutcomeCell outcome={o} routed={o.model !== run.candidates[i].model} />
                    </TableCell>
                  ))}
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      </SectionCard>
    </div>
  );
}

function RunList({ runs, onOpen }: { runs: EvalRun[]; onOpen: (id: string) => void }) {
  if (runs.length === 0) {
    return (
      <SectionCard title="No evaluations yet">
        <p className="text-sm text-muted-foreground">
          Write a test set, then run it from any computer with the tokevo command. With --save its scores appear here.
        </p>
        <pre className="mt-3 overflow-x-auto rounded bg-muted p-3 text-xs">{EXAMPLE}</pre>
      </SectionCard>
    );
  }
  return (
    <SectionCard title="Runs" description={<>Add one with <code className="text-xs">{EXAMPLE}</code></>}>
      <Table data-testid="eval-runs">
        <TableHeader>
          <TableRow>
            <TableHead>Test set</TableHead>
            <TableHead className="text-right">Cases</TableHead>
            <TableHead>Scores</TableHead>
            <TableHead>When</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {runs.map((run) => (
            <TableRow key={run.id}>
              <TableCell className="align-top">
                <Button variant="link" className="h-auto p-0" onClick={() => onOpen(run.id)}>
                  {run.name}
                </Button>
              </TableCell>
              <TableCell className="text-right align-top tabular-nums">{run.cases}</TableCell>
              <TableCell>
                <ul className="space-y-1 text-sm">
                  {run.candidates.map((c) => (
                    <li key={candidateName(c)} className="tabular-nums">
                      <span className="font-mono text-xs">{candidateName(c)}</span>: {percent(scoreOf(run, c))} for {costText(c)}
                    </li>
                  ))}
                </ul>
              </TableCell>
              <TableCell className="align-top text-sm text-muted-foreground">{when(run.created_at)}</TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </SectionCard>
  );
}

interface EvalsProps {
  runId?: string;
  onOpen: (id: string | undefined) => void;
}

export function Evals({ runId, onOpen }: EvalsProps) {
  const [runs, setRuns] = useState<EvalRun[] | null>(null);
  const [run, setRun] = useState<EvalRun | null>(null);
  const [error, setError] = useState("");
  const [deleting, setDeleting] = useState(false);
  const [round, setRound] = useState(0);
  const reload = useCallback(() => setRound((n) => n + 1), []);

  useEffect(() => {
    let current = true;
    Promise.all([evalsService.list(), runId ? evalsService.get(runId) : null])
      .then(([all, one]) => {
        if (!current) return;
        setRuns(all);
        setRun(one);
        setError("");
      })
      .catch((err: unknown) => {
        if (current) setError(errorMessage(err, "Evaluations could not be loaded."));
      });
    return () => {
      current = false;
    };
  }, [runId, round]);

  const remove = async () => {
    if (!run) return;
    try {
      await evalsService.remove(run.id);
      setDeleting(false);
      onOpen(undefined);
    } catch (err) {
      toast.error(errorMessage(err, "The evaluation could not be deleted."));
    }
  };

  const open = runId && run?.id === runId ? run : null;
  return (
    <div className="space-y-6">
      <PageHeader
        icon={<FlaskConical className="h-5 w-5" />}
        title={open ? open.name : "Evals"}
        description={
          open
            ? `${open.cases} cases, ${when(open.created_at)}${open.policy_version ? `, routing policy version ${open.policy_version}` : ""}`
            : "How models and routing policies score on your own test sets, beside what they cost. Scores never change routing by themselves."
        }
        actions={
          <div className="flex gap-2">
            {runId && (
              <Button size="sm" variant="outline" onClick={() => onOpen(undefined)}>
                <ArrowLeft className="mr-2 h-4 w-4" /> All runs
              </Button>
            )}
            {open && (
              <Button size="sm" variant="ghost" className="text-destructive" onClick={() => setDeleting(true)}>
                <Trash2 className="mr-2 h-4 w-4" /> Delete
              </Button>
            )}
            <Button size="sm" variant="outline" onClick={reload}>
              <RefreshCw className="mr-2 h-4 w-4" /> Refresh
            </Button>
          </div>
        }
      />
      {error && (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}
      {!error && (runs === null || (runId && !open)) && <Loader2 className="h-5 w-5 animate-spin text-muted-foreground" />}
      {!error && open && <RunDetail run={open} runs={runs ?? []} />}
      {!error && runs !== null && !runId && <RunList runs={runs} onOpen={onOpen} />}
      <AlertDialog open={deleting} onOpenChange={setDeleting}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Delete this run of {open?.name}?</AlertDialogTitle>
            <AlertDialogDescription>Its scores are removed from this list. The requests stay in usage.</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction onClick={() => void remove()}>Delete</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
