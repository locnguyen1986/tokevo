import { afterEach, describe, expect, it, vi } from "vitest";
import { fakeBackend } from "@/test/dom";
import { loadPlatformScopeTargets } from "./shared";

afterEach(() => vi.unstubAllGlobals());

const orgs = [
  { id: 1, public_id: "org_a", name: "Acme", slug: "acme" },
  { id: 7, public_id: "org_b", name: "Globex", slug: "globex", archived: true },
];

function backend() {
  return fakeBackend(({ path }) => {
    const search = new URL(path, "http://x").searchParams.get("search") ?? "";
    return { data: orgs.filter((o) => o.name.toLowerCase().includes(search.toLowerCase())) };
  });
}

describe("loadPlatformScopeTargets", () => {
  it("offers every organization of the platform, not the operator's own", async () => {
    const sent = backend();
    const options = await loadPlatformScopeTargets("organization", "");
    expect(options.map((o) => [o.value, o.label])).toEqual([
      ["1", "Acme"],
      ["7", "Globex (archived)"],
    ]);
    expect(sent.map((r) => r.path.split("?")[0])).toEqual(["/v1/admin/organizations"]);
  });

  it("finds an organization by name and by numeric id", async () => {
    backend();
    expect((await loadPlatformScopeTargets("organization", "glob")).map((o) => o.value)).toEqual(["7"]);
    expect((await loadPlatformScopeTargets("organization", "7")).map((o) => o.value)).toEqual(["7"]);
  });
});
