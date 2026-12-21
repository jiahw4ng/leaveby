import { describe, expect, it } from "vitest";
import { badge, colour, detail, distance, minutes, title } from "./legs";
import type { Leg } from "./types";

const at = (name?: string) => ({ name, lat: 1.35, lng: 103.85 });

const walk: Leg = { mode: "walk", from: at(), to: at("Bartley Stn"), start: "12:17", end: "12:20", distance_m: 250 };
const bus: Leg = {
  mode: "bus", line: "158", from: at("Bartley Stn"), to: at("Opp Blk 1"), stops: [at("Blk 2")],
  start: "12:20", end: "12:30", distance_m: 3200,
};
const train: Leg = { mode: "mrt", line: "NE", from: at("Serangoon"), to: at("Punggol"), start: "12:28", end: "12:42", distance_m: 7000 };

describe("legs", () => {
  it("colours lines by their code, and the rest by mode", () => {
    expect(colour(train)).toBe("#9900aa");
    expect(colour(bus)).toBe("#1a73e8");
    expect(colour(walk, "dark")).toBe("#9aa0a6");
    expect(colour({ ...train, mode: "lrt", line: "XX" })).toBe("#748477");
    expect(colour({ ...train, line: undefined })).toBe("#333333");
  });

  it("names the line, or falls back to its code", () => {
    expect(title(train)).toBe("North East Line to Punggol");
    expect(title({ ...train, line: "ZZ" })).toBe("ZZ line to Punggol");
    expect(title(bus)).toBe("Bus 158 to Opp Blk 1");
    expect(title(walk)).toBe("Walk 250 m to Bartley Stn");
  });

  it("gives the badge", () => {
    expect(badge(bus)).toBe("🚌 158");
    expect(badge(train)).toBe("NE");
    expect(badge({ ...train, mode: "lrt", line: undefined })).toBe("LRT");
  });

  it("counts stops and minutes", () => {
    expect(detail(bus)).toBe("From Bartley Stn · 2 stops · 10 min");
    expect(detail({ ...bus, stops: undefined })).toBe("From Bartley Stn · 1 stop · 10 min");
    expect(detail(walk)).toBe("3 min");
  });

  it("formats distances", () => {
    expect(distance(950)).toBe("950 m");
    expect(distance(1250)).toBe("1.3 km");
  });

  it("counts minutes past midnight", () => {
    expect(minutes("23:50", "00:10")).toBe(20);
    expect(minutes("12:17", "12:55")).toBe(38);
  });
});
