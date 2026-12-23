import { describe, expect, it } from "vitest";
import type { OrganizationDomain, SSOConnection } from "@/services/admin-service";
import { draftAfterReload, draftFrom, toInput, validateDraft, verifiedDomainNames } from "./sso-model";

const domain = (name: string, status: "pending" | "verified"): OrganizationDomain => ({
  id: name, domain: name, status, verification_method: "dns_txt", auto_join: false,
  record_name: "", record_value: "", created_at: "",
});

const oidc: SSOConnection = {
  id: "sso_1", alias: "tokevo-org-1", protocol: "oidc", display_name: "Acme", metadata_url: "https://idp.acme.test/.well-known/openid-configuration",
  client_id: "tokevo", domains: ["acme.test"], enabled: true, enforced: false, created_at: "", updated_at: "",
};

describe("sso model", () => {
  it("offers only verified domains", () => {
    expect(verifiedDomainNames([domain("b.test", "verified"), domain("p.test", "pending"), domain("a.test", "verified")])).toEqual(["a.test", "b.test"]);
  });

  it("keeps an edited draft on reload, without domains that are no longer verified", () => {
    const loaded = draftFrom(oidc, ["acme.test"]);
    const next = { ...draftFrom(oidc, ["acme.test"]), displayName: "Renamed elsewhere" };
    expect(draftAfterReload(null, null, next, ["acme.test"])).toBe(next);
    expect(draftAfterReload({ ...loaded }, loaded, next, ["acme.test"])).toBe(next);
    const edited = { ...loaded, clientId: "typed", domains: ["acme.test", "gone.test"] };
    expect(draftAfterReload(edited, loaded, next, ["acme.test"])).toEqual({ ...edited, domains: ["acme.test"] });
  });

  it("requires a secret for a new OIDC connection but not for an edit", () => {
    const fresh = { ...draftFrom(null, ["acme.test"]), metadataUrl: "https://idp.acme.test/x", clientId: "c" };
    expect(validateDraft(fresh, null)).toMatch(/client secret/);
    expect(validateDraft({ ...draftFrom(oidc, []) }, oidc)).toBeNull();
  });

  it("requires a metadata URL and a domain", () => {
    expect(validateDraft({ ...draftFrom(oidc, []), metadataUrl: "idp.acme.test" }, oidc)).toMatch(/discovery URL/);
    expect(validateDraft({ ...draftFrom(oidc, []), protocol: "saml", metadataUrl: "" }, oidc)).toMatch(/SAML metadata/);
    expect(validateDraft({ ...draftFrom(oidc, []), domains: [] }, oidc)).toMatch(/verified domain/);
  });

  it("never sends a blank secret, and nothing OIDC for SAML", () => {
    expect(toInput(draftFrom(oidc, []))).not.toHaveProperty("client_secret");
    const saml = toInput({ ...draftFrom(oidc, []), protocol: "saml", clientSecret: "x" });
    expect(saml).not.toHaveProperty("client_id");
    expect(saml).not.toHaveProperty("client_secret");
  });
});
