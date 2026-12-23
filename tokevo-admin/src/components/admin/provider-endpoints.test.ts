import { describe, expect, it } from "vitest";
import { providerAddressUpdate } from "./provider-endpoints";

const single = {
  base_url: "https://old.example.com/v1",
  endpoints: [{ url: "https://old.example.com/v1", weight: 1 }],
};
const several = {
  base_url: "https://a.example.com/v1",
  endpoints: [
    { url: "https://a.example.com/v1", weight: 3 },
    { url: "https://b.example.com/v1", weight: 1, priority: 2 },
  ],
};
const box = (p: { endpoints: { url: string }[] }) => p.endpoints.map((e) => e.url).join("\n");

describe("providerAddressUpdate", () => {
  it("sends nothing when neither box changed", () => {
    expect(providerAddressUpdate(single, { base_url: single.base_url, endpoints: box(single) })).toEqual({});
    expect(providerAddressUpdate(several, { base_url: several.base_url, endpoints: box(several) })).toEqual({});
  });

  it("sends the new Base URL alone, without the stored endpoint", () => {
    expect(
      providerAddressUpdate(single, { base_url: " https://new.example.com/v1 ", endpoints: box(single) }),
    ).toEqual({ base_url: "https://new.example.com/v1" });
  });

  it("replaces the first of several endpoints and keeps the others", () => {
    expect(
      providerAddressUpdate(several, { base_url: "https://new.example.com/v1", endpoints: box(several) }),
    ).toEqual({
      endpoints: [
        { url: "https://new.example.com/v1", weight: 3 },
        { url: "https://b.example.com/v1", weight: 1, priority: 2 },
      ],
    });
  });

  it("sends edited endpoints and keeps the weight of the ones still listed", () => {
    expect(
      providerAddressUpdate(several, {
        base_url: several.base_url,
        endpoints: "https://b.example.com/v1\nhttps://c.example.com/v1",
      }),
    ).toEqual({
      endpoints: [
        { url: "https://b.example.com/v1", weight: 1, priority: 2 },
        { url: "https://c.example.com/v1" },
      ],
    });
  });

  it("falls back to the Base URL when the box is emptied", () => {
    expect(providerAddressUpdate(several, { base_url: several.base_url, endpoints: "" })).toEqual({
      base_url: several.base_url,
    });
  });

  it("refuses two different addresses, and none", () => {
    expect(
      providerAddressUpdate(single, { base_url: "https://x.example.com", endpoints: "https://y.example.com" }),
    ).toHaveProperty("error");
    expect(providerAddressUpdate(single, { base_url: "", endpoints: "" })).toHaveProperty("error");
    expect(providerAddressUpdate(single, { base_url: "", endpoints: box(single) })).toHaveProperty("error");
  });
});
