import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@tokevo/ui";
import { cn } from "@/lib/utils";
import type { ScopeKind } from "@/services/rbac-service";

import { SCOPES } from "./rbac-scope-tree";

type ScopeSelectProps = {
  triggerClassName?: string;
} & (
  | {
      includeAll: true;
      value: ScopeKind | "all";
      onValueChange: (s: ScopeKind | "all") => void;
    }
  | {
      includeAll?: false;
      value: ScopeKind;
      onValueChange: (s: ScopeKind) => void;
    }
);

export function ScopeSelect(props: ScopeSelectProps) {
  return (
    <Select
      value={props.value}
      onValueChange={(next) => props.onValueChange(next as ScopeKind)}
    >
      <SelectTrigger className={cn("h-9", props.triggerClassName)}>
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {props.includeAll && <SelectItem value="all">All scopes</SelectItem>}
        {SCOPES.map((scope) => (
          <SelectItem key={scope.kind} value={scope.kind}>
            {scope.label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}
