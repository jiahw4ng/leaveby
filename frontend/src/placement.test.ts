import { describe, expect, it } from "vitest";
import { placeLabels, toPixel, type Label } from "./placement";

const bartley = { lat: 1.3428, lng: 103.8797 };
const serangoon = { lat: 1.3497, lng: 103.8737 }; // about 1 km away
const punggol = { lat: 1.4053, lng: 103.9023 }; // about 7 km away

const start: Label = { at: bartley, side: "pin", always: true };
const ne: Label = { at: serangoon, side: "beside", text: "NE" };
const pg: Label = { at: punggol, side: "beside", text: "PG" };

describe("placeLabels", () => {
  it("hides a chip that would overlap one shown before it", () => {
    expect(placeLabels([start, ne, pg], 12)).toEqual([true, false, true]);
  });

  it("lets a badge beside a pin's own point show: the pin stands above it", () => {
    const ride: Label = { at: bartley, side: "beside", text: "🚌 158" };
    expect(placeLabels([start, ride], 12)).toEqual([true, true]);
  });

  it("shows it once zoomed in far enough to fit", () => {
    expect(placeLabels([start, ne, pg], 16)).toEqual([true, true, true]);
  });

  it("always shows a label that must be", () => {
    const end: Label = { at: bartley, side: "pin", always: true };
    expect(placeLabels([start, end], 12)).toEqual([true, true]);
  });
});

describe("toPixel", () => {
  it("puts 0,0 in the middle of the world", () => {
    expect(toPixel({ lat: 0, lng: 0 }, 0)).toEqual({ x: 128, y: 128 });
  });
});
