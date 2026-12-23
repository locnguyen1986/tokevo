/** A path of this application, safe to return to after sign-in. */
export function isInternalPath(value: string | null | undefined): value is string {
  return Boolean(value?.startsWith("/")) &&
    !value!.startsWith("//") &&
    !Array.from(value!).some((character) => character === "\\" || character.charCodeAt(0) <= 32);
}
