import { describe, expect, it } from "vitest";
import { badge, colour, detail, fareText, lineName, metres, minutes, textColour, title, transfers } from "./legs";
import type { Leg } from "./types";

const at = (name?: string) => ({ name, lat: 1.35, lng: 103.85 });

const walk: Leg = { mode: "walk", from: at(), to: at("Bartley Stn"), start: "12:17", end: "12:20", distance_m: 250 };
const bus: Leg = {
  mode: "bus", line: "158", from: at("Bartley Stn"), to: at("Opp Blk 1"), stops: [at("Blk 2")],
  start: "12:20", end: "12:30", distance_m: 3200,
};
const lrt: Leg = { mode: "lrt", line: "BP", from: at("Choa Chu Kang"), to: at("Senja"), start: "12:28", end: "12:42", distance_m: 4000 };

describe("legs", () => {
  it("colours buses black, or white on a dark map, so none looks like a train line", () => {
    expect(colour(bus)).toBe("#202124");
    expect(colour(bus, "dark")).toBe("#ffffff");
    expect(textColour(bus, "dark")).toBe("#202124");
    expect(textColour(bus)).toBe("#ffffff");
  });

  it("colours lines by their code, and the rest by mode", () => {
    expect(colour({ ...lrt, mode: "mrt", line: "DT" })).toBe("#005ec4");
    expect(colour(walk, "dark")).toBe("#9aa0a6");
    expect(colour({ ...lrt, line: "XX" })).toBe("#748477");
    expect(colour({ ...lrt, mode: "mrt", line: undefined })).toBe("#333333");
  });

  it("abbreviates lines on the map, and names them in full in the itinerary", () => {
    expect(badge(lrt)).toBe("BP");
    expect(lineName(lrt)).toBe("Bukit Panjang LRT");
    expect(lineName({ ...lrt, line: "ZZ" })).toBe("ZZ");
    expect(badge(bus)).toBe("🚌 158");
    expect(lineName(bus)).toBe("🚌 158");
  });

  it("titles a ride from and to, without repeating the line", () => {
    expect(title(bus)).toBe("Bartley Stn → Opp Blk 1");
    expect(title(lrt)).toBe("Choa Chu Kang → Senja");
    expect(title({ ...bus, from: at() })).toBe("To Opp Blk 1");
    expect(title({ ...lrt, from: at(), to: at() })).toBe("Bukit Panjang LRT");
    expect(title(walk)).toBe("Walk 250 m to Bartley Stn");
  });

  it("counts stops and minutes", () => {
    expect(detail(bus)).toBe("2 stops · 10 min");
    expect(detail({ ...bus, stops: undefined })).toBe("1 stop · 10 min");
    expect(detail(walk)).toBe("3 min");
  });

  it("shows walking, transfers and fares as the chat does", () => {
    expect(metres(640)).toBe("640 m");
    expect(metres(1003.4)).toBe("1,003 m");
    expect(transfers(0)).toBe("no transfers");
    expect(transfers(1)).toBe("1 transfer");
    expect(transfers(2)).toBe("2 transfers");
    expect(fareText({ cents: 186, approx: false })).toBe("$1.86");
    expect(fareText({ cents: 249, approx: true })).toBe("~$2.49");
    expect(fareText(undefined)).toBe("fare unknown");
  });

  it("counts minutes past midnight", () => {
    expect(minutes("23:50", "00:10")).toBe(20);
    expect(minutes("12:17", "12:55")).toBe(38);
  });
});
