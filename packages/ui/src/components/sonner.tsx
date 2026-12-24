"use client";

import type * as React from "react";
import { AlertCircle, CheckCircle, Info, Loader2, Octagon } from "lucide-react";
import { Toaster as Sonner, toast, type ToasterProps } from "sonner";

const Toaster = (props: ToasterProps) => {
  return (
    <Sonner
      theme={(props.theme ?? "system") as ToasterProps["theme"]}
      className="toaster group"
      icons={{
        success: <CheckCircle className="size-4" />,
        info: <Info className="size-4" />,
        warning: <AlertCircle className="size-4" />,
        error: <Octagon className="size-4" />,
        loading: <Loader2 className="size-4 animate-spin" />,
      }}
      style={
        {
          "--normal-bg": "var(--popover)",
          "--normal-text": "var(--popover-foreground)",
          "--normal-border": "var(--border)",
          "--border-radius": "var(--radius)",
          "--width": "420px",
        } as React.CSSProperties
      }
      {...props}
    />
  );
};

export { Toaster, toast };
