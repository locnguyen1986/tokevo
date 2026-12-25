import { act, type ReactNode } from "react";
import { createRoot, type Root } from "react-dom/client";
import { expect, vi } from "vitest";

let mounted: { root: Root; host: HTMLElement } | null = null;

export async function mount(node: ReactNode): Promise<void> {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  const host = document.body.appendChild(document.createElement("div"));
  const root = createRoot(host);
  mounted = { root, host };
  await act(async () => root.render(node));
}

export async function unmount(): Promise<void> {
  const current = mounted;
  mounted = null;
  await act(async () => current?.root.unmount());
  current?.host.remove();
}

export const pageText = () => document.body.textContent ?? "";

const eventually = <T,>(read: () => T): Promise<T> =>
  vi.waitFor(async () => {
    await act(async () => {});
    return read();
  });

export const shows = (text: string) => eventually(() => expect(pageText()).toContain(text));

export function button(name: string): HTMLButtonElement | undefined {
  return [...document.querySelectorAll("button")].find((b) => b.textContent?.trim() === name);
}

export async function press(name: string): Promise<void> {
  const found = await eventually(() => {
    const match = button(name);
    if (!match) throw new Error(`no button "${name}" in: ${pageText()}`);
    return match;
  });
  await act(async () => found.click());
}

export async function field(label: string): Promise<HTMLInputElement> {
  return eventually(() => {
    const match = [...document.querySelectorAll("label")].find((l) => l.textContent?.trim() === label)?.control;
    if (!(match instanceof HTMLInputElement)) throw new Error(`no field "${label}" in: ${pageText()}`);
    return match;
  });
}

export async function fill(label: string, value: string): Promise<void> {
  const input = await field(label);
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")?.set?.call(input, value);
    input.dispatchEvent(new Event("input", { bubbles: true }));
  });
}
