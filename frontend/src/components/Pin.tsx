// The pins' colours: green for Start and red for End, each with a darker
// dot in its head.
const colours = {
  start: { body: "#188038", dot: "#0d5323" },
  end: { body: "#d93025", dot: "#8c1d18" },
};

// Pin is a map pin, the teardrop shape with a dot in its head. Circles on
// the map are kept for stops. On the map it has a white outline, to stand
// out from the streets.
export function Pin({ kind, size = 28, outlined = false }: { kind: "start" | "end"; size?: number; outlined?: boolean }) {
  const c = colours[kind];
  return (
    <svg
      width={size}
      height={(size * 36) / 26}
      viewBox="0 0 26 36"
      aria-hidden="true"
      style={{ display: "block", overflow: "visible" }}
    >
      <path
        fill={c.body}
        stroke={outlined ? "#ffffff" : "none"}
        strokeWidth={1.5}
        d="M13 1C6.4 1 1 6.3 1 12.9c0 8.6 10.3 20.3 11.2 21.4a1 1 0 0 0 1.6 0C14.7 33.2 25 21.5 25 12.9 25 6.3 19.6 1 13 1z"
      />
      <circle fill={c.dot} cx="13" cy="13" r="4.6" />
    </svg>
  );
}
