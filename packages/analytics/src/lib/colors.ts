
export const SERIES_COLOR = {
  requests: "var(--chart-1)",
  prompt: "var(--chart-1)",
  completion: "var(--chart-2)",
  cost: "var(--chart-3)",
  errors: "var(--chart-5)",
  latencyAvg: "var(--chart-3)",
  latencyP95: "var(--chart-4)",
  ttft: "var(--chart-6)",
  other: "var(--muted-foreground)",
} as const;

export const GROUP_COLORS = [
  "var(--chart-1)",
  "var(--chart-2)",
  "var(--chart-3)",
  "var(--chart-4)",
  "var(--chart-5)",
  "var(--chart-6)",
  "var(--chart-7)",
  "var(--chart-8)",
] as const;

export const OTHER_KEY = "__other__";

export function groupColor(index: number): string {
  return GROUP_COLORS[index % GROUP_COLORS.length];
}

export const CHART_CHROME = {
  grid: "var(--border)",
  cursor: "var(--muted)",
  axis: { tickLine: false, axisLine: false, tick: { fontSize: 11, fill: "var(--muted-foreground)" } },
} as const;
