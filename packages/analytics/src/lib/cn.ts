import { clsx, type ClassValue } from "clsx";
import { twMerge } from "tailwind-merge";

/** Class composition — the same helper every @tokevo/ui component uses. */
export function cn(...inputs: ClassValue[]): string {
  return twMerge(clsx(inputs));
}
