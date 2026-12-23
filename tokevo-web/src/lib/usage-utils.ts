/** Date ranges for the personal usage pages. @tokevo/analytics has its own. */

type DateRangePreset = "15m" | "1h" | "4h" | "12h" | "24h" | "7d" | "14d" | "30d" | "90d" | "all";

const ALL_TIME_START_DATE = "2020-01-01";
export function getDateRange(preset: DateRangePreset): {
  startDate: string;
  endDate: string;
} {
  const endDate = new Date();

  if (preset === "all") {
    return {
      startDate: ALL_TIME_START_DATE,
      endDate: endDate.toISOString().split("T")[0],
    };
  }

  const startDate = new Date();

  switch (preset) {
    case "15m": startDate.setMinutes(startDate.getMinutes() - 15); break;
    case "1h": startDate.setHours(startDate.getHours() - 1); break;
    case "4h": startDate.setHours(startDate.getHours() - 4); break;
    case "12h": startDate.setHours(startDate.getHours() - 12); break;
    case "24h": startDate.setHours(startDate.getHours() - 24); break;
    case "7d": startDate.setDate(startDate.getDate() - 7); break;
    case "14d": startDate.setDate(startDate.getDate() - 14); break;
    case "30d": startDate.setDate(startDate.getDate() - 30); break;
    case "90d": startDate.setDate(startDate.getDate() - 90); break;
  }

  const isRealtime = ["15m", "1h", "4h", "12h", "24h"].includes(preset);

  return {
    startDate: isRealtime ? startDate.toISOString() : startDate.toISOString().split("T")[0],
    endDate: isRealtime ? endDate.toISOString() : endDate.toISOString().split("T")[0],
  };
}
