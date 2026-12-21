import type { Route } from "./types";

// sampleRoute is a made-up trip for `npm run dev` (open /?sample), so the
// map can be worked on outside Telegram. It has no Google polylines, so
// rides are drawn as straight lines through their stops. It is not in the
// build.
export const sampleRoute: Route = {
  from: { name: "Bartley MRT Station (CC12)", lat: 1.3428, lng: 103.8797 },
  to: { name: "Oasis LRT Station (PE6)", lat: 1.4024, lng: 103.9126 },
  leave: "12:17",
  arrive: "12:55",
  arrive_by: "13:00",
  legs: [
    {
      mode: "mrt", line: "CC",
      from: { name: "Bartley", lat: 1.3428, lng: 103.8797 },
      to: { name: "Serangoon", lat: 1.3497, lng: 103.8737 },
      start: "12:17", end: "12:21", distance_m: 1100,
    },
    {
      mode: "walk",
      from: { lat: 1.3497, lng: 103.8737 },
      to: { name: "Serangoon", lat: 1.3501, lng: 103.8732 },
      start: "12:21", end: "12:25", distance_m: 180,
    },
    {
      mode: "mrt", line: "NE",
      from: { name: "Serangoon", lat: 1.3501, lng: 103.8732 },
      to: { name: "Punggol", lat: 1.4053, lng: 103.9023 },
      stops: [
        { name: "Kovan", lat: 1.3603, lng: 103.8853 },
        { name: "Hougang", lat: 1.3712, lng: 103.8925 },
        { name: "Buangkok", lat: 1.3829, lng: 103.8932 },
        { name: "Sengkang", lat: 1.3917, lng: 103.8954 },
      ],
      start: "12:25", end: "12:39", distance_m: 7400,
    },
    {
      mode: "walk",
      from: { lat: 1.4053, lng: 103.9023 },
      to: { name: "Punggol LRT", lat: 1.4049, lng: 103.9030 },
      start: "12:39", end: "12:43", distance_m: 120,
    },
    {
      mode: "lrt", line: "PG",
      from: { name: "Punggol", lat: 1.4049, lng: 103.9030 },
      to: { name: "Oasis", lat: 1.4022, lng: 103.9127 },
      stops: [
        { name: "Cove", lat: 1.3994, lng: 103.9058 },
        { name: "Meridian", lat: 1.3969, lng: 103.9088 },
        { name: "Coral Edge", lat: 1.3939, lng: 103.9126 },
        { name: "Riviera", lat: 1.3945, lng: 103.9161 },
        { name: "Kadaloor", lat: 1.3996, lng: 103.9165 },
      ],
      start: "12:43", end: "12:53", distance_m: 3100,
    },
    {
      mode: "walk",
      from: { lat: 1.4022, lng: 103.9127 },
      to: { lat: 1.4024, lng: 103.9126 },
      start: "12:53", end: "12:55", distance_m: 40,
    },
  ],
};
