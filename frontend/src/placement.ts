import type { Point } from "./types";

// A Label is drawn at a point: a pin standing on it (Start and End), or a
// chip beside it (a ride's badge).
export type Label = {
  at: Point;
  side: "pin" | "beside";
  text?: string; // a chip's
  always?: boolean; // shown even if it overlaps
};

type Box = { left: number; top: number; right: number; bottom: number };

// These match badgeSx in components/RouteMap.tsx, roughly: a chip's
// height, its gap from its point, and its width per character plus padding.
const chipHeight = 22;
const gap = 14;
const charWidth = 7.5;
const padding = 14;
const margin = 2;
// The pin as Pin in components/Pin.tsx draws it, standing on its point.
// Only its head, above its narrow tip, can cover anything.
const pin = { width: 28, height: 39, tip: 14 };

// placeLabels says which labels to show at a zoom: in order, each is shown
// unless its chip would overlap one shown before it. So put the most
// important first.
export function placeLabels(labels: Label[], zoom: number): boolean[] {
  const placed: Box[] = [];
  return labels.map((l) => {
    const b = box(l, zoom);
    if (!l.always && placed.some((p) => overlaps(p, b))) return false;
    placed.push(b);
    return true;
  });
}

function box(l: Label, zoom: number): Box {
  const { x, y } = toPixel(l.at, zoom);
  if (l.side === "pin") {
    return { left: x - pin.width / 2, right: x + pin.width / 2, top: y - pin.height, bottom: y - pin.tip };
  }
  const w = [...(l.text ?? "")].length * charWidth + padding;
  return { left: x + gap, right: x + gap + w, top: y - chipHeight / 2, bottom: y + chipHeight / 2 };
}

function overlaps(a: Box, b: Box): boolean {
  return a.left < b.right + margin && b.left < a.right + margin && a.top < b.bottom + margin && b.top < a.bottom + margin;
}

// toPixel is where a point is, in pixels, on the whole world's Web Mercator
// map at a zoom, as Google draws it.
export function toPixel(p: Point, zoom: number): { x: number; y: number } {
  const size = 256 * 2 ** zoom;
  const sin = Math.sin((p.lat * Math.PI) / 180);
  return {
    x: ((p.lng + 180) / 360) * size,
    y: (0.5 - Math.log((1 + sin) / (1 - sin)) / (4 * Math.PI)) * size,
  };
}
