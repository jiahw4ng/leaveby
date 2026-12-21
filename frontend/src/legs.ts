import type { Fare, Leg } from "./types";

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

export type Scheme = "light" | "dark";

// Buses are black, or white on a dark map, so no bus looks like a train
// line (the Downtown Line is blue).
const busColour = { light: "#202124", dark: "#ffffff" };
const walkColour = { light: "#5f6368", dark: "#9aa0a6" };
const lrtColour = "#748477";
const mrtColour = "#333333";

export function colour(leg: Leg, scheme: Scheme = "light"): string {
  switch (leg.mode) {
    case "walk":
      return walkColour[scheme];
    case "bus":
      return busColour[scheme];
    default:
      return lines[leg.line ?? ""]?.colour ?? (leg.mode === "lrt" ? lrtColour : mrtColour);
  }
}

// textColour is for text on a leg's colour: dark on a white bus, else white.
export function textColour(leg: Leg, scheme: Scheme = "light"): string {
  return leg.mode === "bus" && scheme === "dark" ? "#202124" : "#ffffff";
}

// badge is the leg's short name, on its map label: "🚌 158", "BP".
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

// lineName is the leg's name in the itinerary: "🚌 158", "Bukit Panjang LRT".
export function lineName(leg: Leg): string {
  if (leg.mode !== "mrt" && leg.mode !== "lrt") return badge(leg);
  return lines[leg.line ?? ""]?.name ?? badge(leg);
}

// title is the leg's first line in the itinerary: where a ride goes from
// and to, or how far a walk is.
export function title(leg: Leg): string {
  if (leg.mode === "walk") {
    return "Walk " + metres(leg.distance_m) + (leg.to.name ? " to " + leg.to.name : "");
  }
  const { from, to } = leg;
  if (from.name && to.name) return from.name + " → " + to.name;
  return to.name ? "To " + to.name : from.name ? "From " + from.name : lineName(leg);
}

// detail is the leg's second line: how many stops, and how long.
export function detail(leg: Leg): string {
  const mins = minutes(leg.start, leg.end) + " min";
  if (leg.mode === "walk") return mins;
  const n = (leg.stops?.length ?? 0) + 1;
  return n + (n === 1 ? " stop" : " stops") + " · " + mins;
}

// metres shows a distance as the chat does: "640 m", "1,003 m".
export function metres(m: number): string {
  return Math.round(m).toLocaleString("en-SG") + " m";
}

export function transfers(n: number): string {
  return n === 0 ? "no transfers" : n + (n === 1 ? " transfer" : " transfers");
}

// fareText shows a fare as the chat does: "$1.86", "~$2.49" when
// approximate, or "fare unknown".
export function fareText(f?: Fare): string {
  if (!f) return "fare unknown";
  return (f.approx ? "~" : "") + "$" + (f.cents / 100).toFixed(2);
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
