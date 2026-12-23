import { ChevronsUpDown, LogOut } from "lucide-react";
import type * as React from "react";

import { Avatar, AvatarFallback, AvatarImage } from "./avatar";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "./dropdown-menu";
import { SidebarMenu, SidebarMenuButton, SidebarMenuItem, useSidebar } from "./sidebar";
import { ThemeMenuRow } from "./theme";

interface WorkspaceAccountMenuItem {
  id: string;
  label: string;
  icon?: React.ReactNode;
  onSelect: () => void;
}

interface WorkspaceAccountMenuProps {
  name: string;
  email?: string;
  avatarUrl?: string;
  items?: WorkspaceAccountMenuItem[];
  active?: boolean;
  onLogout: () => void;
}

function accountInitials(name: string): string {
  const local = name.includes("@") ? name.split("@")[0] : name;
  const parts = local.split(/[\s._-]+/).filter(Boolean);
  if (parts.length >= 2) return (parts[0][0] + parts[1][0]).toUpperCase();
  return local.slice(0, 2).toUpperCase() || "?";
}

function WorkspaceAccountMenu({ name, email, avatarUrl, items = [], active = false, onLogout }: WorkspaceAccountMenuProps) {
  const { state, isMobile, setOpenMobile } = useSidebar();
  const collapsed = state === "collapsed" && !isMobile;
  const secondLine = email && email !== name ? email : null;
  const select = (action: () => void) => () => {
    if (isMobile) setOpenMobile(false);
    action();
  };

  return (
    <SidebarMenu>
      <SidebarMenuItem>
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <SidebarMenuButton size="lg" isActive={active} tooltip={name} aria-label={`${name}, account menu`}>
              <Avatar className="size-8">
                {avatarUrl ? <AvatarImage src={avatarUrl} alt="" /> : null}
                <AvatarFallback className="text-xs font-semibold" aria-hidden="true">
                  {accountInitials(name)}
                </AvatarFallback>
              </Avatar>
              <span className="grid min-w-0 flex-1 leading-tight">
                <span className="truncate font-medium">{name}</span>
                {secondLine ? <span className="truncate text-xs text-muted-foreground">{secondLine}</span> : null}
              </span>
              <ChevronsUpDown className="ml-auto text-muted-foreground" aria-hidden="true" />
            </SidebarMenuButton>
          </DropdownMenuTrigger>
          <DropdownMenuContent
            side={collapsed ? "right" : "top"}
            align={collapsed ? "end" : "start"}
            sideOffset={collapsed ? 8 : 4}
            className={collapsed ? "min-w-56" : "w-(--radix-dropdown-menu-trigger-width)"}
          >
            <DropdownMenuLabel className="font-normal">
              <span className="block truncate text-sm font-medium">{name}</span>
              {secondLine ? <span className="block truncate text-xs text-muted-foreground">{secondLine}</span> : null}
            </DropdownMenuLabel>
            <DropdownMenuSeparator />
            {items.map((item) => (
              <DropdownMenuItem key={item.id} onSelect={select(item.onSelect)} className="gap-2">
                {item.icon}
                {item.label}
              </DropdownMenuItem>
            ))}
            <ThemeMenuRow />
            <DropdownMenuSeparator />
            <DropdownMenuItem onSelect={select(onLogout)} className="gap-2">
              <LogOut />
              Log out
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </SidebarMenuItem>
    </SidebarMenu>
  );
}

export { WorkspaceAccountMenu, accountInitials, type WorkspaceAccountMenuItem, type WorkspaceAccountMenuProps };
