import { useEffect, useState } from "react";

import { platformSettingsService } from "@/services/platform-settings-service";

export type PriceSource = "loading" | "unknown" | "offerings" | "legacy";

export function usePriceSource(): PriceSource {
  const [source, setSource] = useState<PriceSource>("loading");
  useEffect(() => {
    let current = true;
    platformSettingsService
      .list()
      .then(({ data }) => {
        const row = data.find((e) => e.config_key === "PRICE_SOURCE");
        const value = row ? row.applied_value || row.config_value : "";
        if (current) setSource(value === "" ? "unknown" : value === "offerings" ? "offerings" : "legacy");
      })
      .catch(() => {
        if (current) setSource("unknown");
      });
    return () => {
      current = false;
    };
  }, []);
  return source;
}
