import * as React from "react";

import {
  Drawer,
  DrawerClose,
  DrawerContent,
  DrawerHeader,
  DrawerTitle,
  DrawerTrigger,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@tokevo/ui";
import { useIsMobile } from "../hooks/use-mobile";
import { cn } from "../lib/utils";

// A menu that is a dropdown on a wide screen and a bottom drawer on a phone.
const DropDrawerContext = React.createContext<{ isMobile: boolean }>({
  isMobile: false,
});

function DropDrawer({
  children,
  ...props
}:
  | React.ComponentProps<typeof Drawer>
  | React.ComponentProps<typeof DropdownMenu>) {
  const isMobile = useIsMobile();
  const Menu = isMobile ? Drawer : DropdownMenu;

  return (
    <DropDrawerContext.Provider value={{ isMobile }}>
      <Menu
        data-slot="drop-drawer"
        {...(isMobile && { autoFocus: true })}
        {...props}
      >
        {children}
      </Menu>
    </DropDrawerContext.Provider>
  );
}

function DropDrawerTrigger({
  children,
  ...props
}:
  | React.ComponentProps<typeof DrawerTrigger>
  | React.ComponentProps<typeof DropdownMenuTrigger>) {
  const { isMobile } = React.useContext(DropDrawerContext);
  const Trigger = isMobile ? DrawerTrigger : DropdownMenuTrigger;

  return (
    <Trigger data-slot="drop-drawer-trigger" {...props}>
      {children}
    </Trigger>
  );
}

function DropDrawerContent({
  className,
  children,
  ...props
}:
  | React.ComponentProps<typeof DrawerContent>
  | React.ComponentProps<typeof DropdownMenuContent>) {
  const { isMobile } = React.useContext(DropDrawerContext);

  if (isMobile) {
    return (
      <DrawerContent
        data-slot="drop-drawer-content"
        className={cn("max-h-[90vh]", className)}
        {...props}
      >
        <DrawerHeader className="sr-only">
          <DrawerTitle>Menu</DrawerTitle>
        </DrawerHeader>
        <div className="max-h-[70vh] space-y-1.5 overflow-y-auto pb-6">
          {children}
        </div>
      </DrawerContent>
    );
  }

  return (
    <DropdownMenuContent
      data-slot="drop-drawer-content"
      align="end"
      sideOffset={4}
      className={cn(
        "max-h-(--radix-dropdown-menu-content-available-height) min-w-[220px] overflow-y-auto",
        className,
      )}
      {...props}
    >
      {children}
    </DropdownMenuContent>
  );
}

function DropDrawerItem({
  className,
  children,
  onSelect,
  onClick,
  variant = "default",
  inset,
  disabled,
  ...props
}: React.ComponentProps<typeof DropdownMenuItem>) {
  const { isMobile } = React.useContext(DropDrawerContext);

  if (isMobile) {
    return (
      <DrawerClose asChild>
        <div
          data-slot="drop-drawer-item"
          data-variant={variant}
          data-inset={inset}
          data-disabled={disabled}
          className={cn(
            "mx-2 my-1.5 flex cursor-pointer items-center gap-2 rounded-md px-4 py-2",
            inset && "pl-8",
            variant === "destructive" && "text-destructive",
            disabled && "pointer-events-none opacity-50",
            className,
          )}
          onClick={(e) => {
            if (disabled) return;
            onClick?.(e);
            onSelect?.(e as unknown as Event);
          }}
          aria-disabled={disabled}
          {...props}
        >
          {children}
        </div>
      </DrawerClose>
    );
  }

  return (
    <DropdownMenuItem
      data-slot="drop-drawer-item"
      className={className}
      onSelect={onSelect}
      onClick={onClick}
      variant={variant}
      inset={inset}
      disabled={disabled}
      {...props}
    >
      {children}
    </DropdownMenuItem>
  );
}

export { DropDrawer, DropDrawerContent, DropDrawerItem, DropDrawerTrigger };
