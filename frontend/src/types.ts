// The route as /api/route sends it (internal/web/route.go).

export type Point = {
  name?: string;
  lat: number;
  lng: number;
};

export type Mode = "walk" | "bus" | "mrt" | "lrt";

export type Leg = {
  mode: Mode;
  line?: string; // "158" for a bus, "NE" for a train line
  from: Point;
  to: Point;
  stops?: Point[]; // passed without alighting
  start: string; // "12:20", Singapore time
  end: string;
  distance_m: number;
  path?: string[]; // Google's encoded polylines, one per step
};

export type Route = {
  from: Point;
  to: Point;
  leave: string;
  arrive: string;
  arrive_by: string;
  legs: Leg[];
  walk_m: number; // all the walk legs
  transfers: number;
  fare?: Fare; // absent when unknown
};

export type Fare = {
  cents: number;
  approx: boolean; // e.g. with an express bus
};
