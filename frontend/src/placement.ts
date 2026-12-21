import type { Point } from "./types";

// A Label is a chip drawn by a point: above it (Start and End) or beside
// it (a ride's badge).
export type Label = {
  at: Point;
  side: "above" | "beside";
  text: string;
  always?: boolean; // shown even if it overlaps
};

type Box = { left: number; top: number; right: number; bottom: number };

// These match .chip in styles.css, roughly: a chip's height, its gap from
// its point, and its width per character plus padding.
const chipHeight = 22;
const gap = 14;
const charWidth = 7.5;
const padding = 14;
const margin = 2;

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
  const w = [...l.text].length * charWidth + padding;
  return l.side === "above"
    ? { left: x - w / 2, right: x + w / 2, top: y - gap - chipHeight, bottom: y - gap }
    : { left: x + gap, right: x + gap + w, top: y - chipHeight / 2, bottom: y + chipHeight / 2 };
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
