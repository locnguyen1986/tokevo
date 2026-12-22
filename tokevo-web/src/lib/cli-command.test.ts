import { describe, expect, it } from "vitest";

import { cliCommandName } from "./cli-command";

describe("cliCommandName", () => {
  it("names the band binary for the known band hosts", () => {
    expect(cliCommandName("https://api-stag.example.com/")).toBe("tokevo-stag");
    expect(cliCommandName("https://stag.example.com/")).toBe("tokevo-stag");
    expect(cliCommandName("https://api-dev.example.com/")).toBe("tokevo-dev");
    expect(cliCommandName("https://dev.example.com/")).toBe("tokevo-dev");
    expect(cliCommandName("https://api.example.com/")).toBe("tokevo");
    expect(cliCommandName("https://example.com/")).toBe("tokevo");
  });

  it("matches the whole host, not a substring", () => {
    expect(cliCommandName("https://api-stag.example.com.evil.example/")).toBe("tokevo");
    expect(cliCommandName("https://notapi-stag.example.com/")).toBe("tokevo");
  });

  it("falls back to the plain binary for local stacks, custom gateways and junk", () => {
    expect(cliCommandName("http://localhost:8080/")).toBe("tokevo");
    expect(cliCommandName("https://gateway.example.com/")).toBe("tokevo");
    expect(cliCommandName("not a url")).toBe("tokevo");
  });

  it("defaults to this deployment's API origin", () => {
    // vitest stubs TOKEVO_API_BASE_URL to "/" against a localhost page.
    expect(cliCommandName()).toBe("tokevo");
  });
});
