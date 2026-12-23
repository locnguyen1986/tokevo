import { Select, SelectContent, SelectGroup, SelectItem, SelectLabel, SelectSeparator, SelectTrigger, SelectValue } from "@tokevo/ui";
import { ADVANCED_ROLES, organizationRoleHelp, organizationRoleLabels, type PeopleRole } from "@/components/admin/people-model";

/** Picks an organization role: Member and Admin first, the rest under Advanced. */
export function RoleSelect({ value, roles, label, disabled, onChange, className }: {
  value: string;
  /** Roles the caller may give; the current role is shown but not offered. */
  roles: PeopleRole[];
  label: string;
  disabled?: boolean;
  onChange: (role: PeopleRole) => void;
  className?: string;
}) {
  const listed = (roles as string[]).includes(value) ? roles : [value as PeopleRole, ...roles];
  const item = (role: PeopleRole) => (
    <SelectItem key={role} value={role} textValue={organizationRoleLabels[role]} disabled={!roles.includes(role)}>
      <span className="flex flex-col text-left">
        <span>{organizationRoleLabels[role] ?? role}</span>
        {organizationRoleHelp[role] ? <span className="max-w-64 text-xs text-muted-foreground">{organizationRoleHelp[role]}</span> : null}
      </span>
    </SelectItem>
  );
  const advanced = listed.filter((role) => ADVANCED_ROLES.includes(role));
  return (
    <Select value={value} onValueChange={(next) => onChange(next as PeopleRole)} disabled={disabled}>
      <SelectTrigger aria-label={label} className={className}>
        <SelectValue>{organizationRoleLabels[value] ?? value}</SelectValue>
      </SelectTrigger>
      <SelectContent>
        {listed.filter((role) => !ADVANCED_ROLES.includes(role)).map(item)}
        {advanced.length > 0 ? (
          <>
            <SelectSeparator />
            <SelectGroup>
              <SelectLabel>Advanced</SelectLabel>
              {advanced.map(item)}
            </SelectGroup>
          </>
        ) : null}
      </SelectContent>
    </Select>
  );
}
