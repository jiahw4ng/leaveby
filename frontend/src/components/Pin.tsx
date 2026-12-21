// Pin is a map pin, the teardrop shape with a dot in its head: green for
// Start and red for End. Circles on the map are kept for stops.
export function Pin({ kind, size = 28 }: { kind: "start" | "end"; size?: number }) {
  return (
    <svg className={"pin " + kind} width={size} height={(size * 36) / 26} viewBox="0 0 26 36" aria-hidden="true">
      <path
        className="pin-body"
        d="M13 1C6.4 1 1 6.3 1 12.9c0 8.6 10.3 20.3 11.2 21.4a1 1 0 0 0 1.6 0C14.7 33.2 25 21.5 25 12.9 25 6.3 19.6 1 13 1z"
      />
      <circle className="pin-dot" cx="13" cy="13" r="4.6" />
    </svg>
  );
}
