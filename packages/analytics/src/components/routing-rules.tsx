import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@tokevo/ui";
import type { RoutingRuleRow } from "../types";
import { formatCurrency, formatInt, formatPercent, parseNumber } from "../lib/format";
import { ruleOutcomeLabel } from "../lib/routing";
import { Panel } from "./states";

const ORDER = ["on", "canary", "control", "shadow"];

export function RoutingRules({ rows }: { rows?: RoutingRuleRow[] }) {
  if (!rows?.length) return null;
  const sorted = [...rows].sort((a, b) => a.rule.localeCompare(b.rule) || ORDER.indexOf(a.outcome) - ORDER.indexOf(b.outcome));
  return (
    <Panel
      title="By rule"
      description="Requests a routing rule decided, and those it was only tried on. With its model compares what the tried requests cost with the same tokens at the price of the model the rule would have chosen."
    >
      <Table data-testid="routing-rules">
        <TableHeader>
          <TableRow>
            {["Rule", "Outcome", "Requests", "Spend", "Per request", "With its model", "Errors"].map((h) => (
              <TableHead key={h}>{h}</TableHead>
            ))}
          </TableRow>
        </TableHeader>
        <TableBody>
          {sorted.map((r) => (
            <TableRow key={`${r.rule}|${r.outcome}`}>
              <TableCell className="font-mono text-xs">{r.rule}</TableCell>
              <TableCell>{ruleOutcomeLabel(r.outcome)}</TableCell>
              <TableCell className="tabular-nums">{formatInt(r.requests)}</TableCell>
              <TableCell className="tabular-nums">{formatCurrency(r.spend_usd)}</TableCell>
              <TableCell className="tabular-nums">{r.cost_per_request == null ? "—" : formatCurrency(r.cost_per_request)}</TableCell>
              <TableCell className="tabular-nums">
                <Difference row={r} />
              </TableCell>
              <TableCell className="tabular-nums">{formatPercent(r.error_rate, 1)}</TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </Panel>
  );
}

function Difference({ row }: { row: RoutingRuleRow }) {
  if (row.priced_requests === 0) return <>—</>;
  const difference = parseNumber(row.rule_cost_usd) - parseNumber(row.priced_spend_usd);
  return (
    <span title={row.priced_requests < row.requests ? `${formatInt(row.priced_requests)} of ${formatInt(row.requests)} requests priced at both` : undefined}>
      {formatCurrency(row.rule_cost_usd)}{" "}
      <span className="text-muted-foreground">
        ({difference > 0 ? "+" : "−"}
        {formatCurrency(Math.abs(difference))})
      </span>
    </span>
  );
}
