import { describe, expect, it } from "vitest";
import { headersFromRows, rowsFromHeaders, upstreamHeadersError } from "./upstream-headers";

describe("upstream headers", () => {
  it("round-trips rows and drops blank rows", () => {
    const rows = rowsFromHeaders({ "Anthropic-Workspace-Id": "wrkspc_1", "Anthropic-Beta": "x" });
    expect(rows[0].name).toBe("Anthropic-Beta");
    expect(headersFromRows([...rows, { name: " ", value: "" }])).toEqual({
      "Anthropic-Beta": "x",
      "Anthropic-Workspace-Id": "wrkspc_1",
    });
  });

  it("accepts a workspace header", () => {
    expect(upstreamHeadersError([{ name: "anthropic-workspace-id", value: "wrkspc_1" }])).toBeNull();
  });

  it.each([
    [{ name: "Authorization", value: "Bearer x" }, "set by Tokevo"],
    [{ name: "x-api-key", value: "k" }, "set by Tokevo"],
    [{ name: "X-Tokevo-Tag", value: "k" }, "set by Tokevo"],
    [{ name: "bad name", value: "v" }, "not a valid header name"],
    [{ name: "X-Custom", value: "" }, "needs a value"],
    [{ name: "", value: "v" }, "needs a name"],
    [{ name: "X-Custom", value: "a\nb" }, "cannot carry"],
  ])("refuses %o", (row, message) => {
    expect(upstreamHeadersError([row])).toContain(message);
  });

  it("refuses a duplicate by case", () => {
    expect(
      upstreamHeadersError([
        { name: "x-custom", value: "a" },
        { name: "X-Custom", value: "b" },
      ]),
    ).toContain("twice");
  });
});
