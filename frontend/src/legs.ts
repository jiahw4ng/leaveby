import type { Leg } from "./types";

// Singapore's rail line colours and names, by line code.
const lines: Record<string, { colour: string; name: string }> = {
  NS: { colour: "#d42e12", name: "North–South Line" },
  EW: { colour: "#009645", name: "East–West Line" },
  CG: { colour: "#009645", name: "Changi Airport Branch" },
  NE: { colour: "#9900aa", name: "North East Line" },
  CC: { colour: "#fa9e0d", name: "Circle Line" },
  CE: { colour: "#fa9e0d", name: "Circle Line Extension" },
  DT: { colour: "#005ec4", name: "Downtown Line" },
  TE: { colour: "#9d5b25", name: "Thomson–East Coast Line" },
  BP: { colour: "#748477", name: "Bukit Panjang LRT" },
  SK: { colour: "#748477", name: "Sengkang LRT" },
  PG: { colour: "#748477", name: "Punggol LRT" },
};

export const busColour = "#1a73e8";
const lrtColour = "#748477";
const mrtColour = "#333333";
const walkColour = { light: "#5f6368", dark: "#9aa0a6" };

export type Scheme = "light" | "dark";

export function colour(leg: Leg, scheme: Scheme = "light"): string {
  switch (leg.mode) {
    case "walk":
      return walkColour[scheme];
    case "bus":
      return busColour;
    default:
      return lines[leg.line ?? ""]?.colour ?? (leg.mode === "lrt" ? lrtColour : mrtColour);
  }
}

// badge is the short text on the leg's map label and list row.
export function badge(leg: Leg): string {
  switch (leg.mode) {
    case "walk":
      return "Walk";
    case "bus":
      return "🚌 " + (leg.line ?? "Bus");
    default:
      return leg.line || (leg.mode === "lrt" ? "LRT" : "MRT");
  }
}

// title is the leg's first line in the list.
export function title(leg: Leg): string {
  const to = leg.to.name ? " to " + leg.to.name : "";
  switch (leg.mode) {
    case "walk":
      return "Walk " + distance(leg.distance_m) + to;
    case "bus":
      return "Bus " + (leg.line ?? "") + to;
    default:
      return (lines[leg.line ?? ""]?.name ?? (leg.line ? leg.line + " line" : "Train")) + to;
  }
}

// detail is the leg's second line: how long, and for a ride where from and
// how many stops.
export function detail(leg: Leg): string {
  const mins = minutes(leg.start, leg.end) + " min";
  if (leg.mode === "walk") return mins;
  const n = (leg.stops?.length ?? 0) + 1;
  const from = leg.from.name ? "From " + leg.from.name + " · " : "";
  return from + n + (n === 1 ? " stop" : " stops") + " · " + mins;
}

export function distance(m: number): string {
  return m < 1000 ? m + " m" : (m / 1000).toFixed(1) + " km";
}

// minutes is how long from one "15:04" time to another, past midnight too.
export function minutes(from: string, to: string): number {
  const d = toMinutes(to) - toMinutes(from);
  return d < 0 ? d + 24 * 60 : d;
}

function toMinutes(hhmm: string): number {
  const [h, m] = hhmm.split(":").map(Number);
  return h * 60 + m;
}
