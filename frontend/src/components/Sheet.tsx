import { useEffect, useRef } from "react";
import { colour, detail, fareText, lineName, metres, minutes, textColour, title, transfers, type Scheme } from "../legs";
import type { Route } from "../types";
import { Pin } from "./Pin";

type Props = {
  route: Route;
  scheme: Scheme;
  selected: number | null;
  onSelect: (leg: number | null) => void;
};

// Sheet is the panel under the map: the trip at a glance, then its legs as
// a timeline from the Start pin to the End pin. Tapping a leg selects it on
// the map; tapping it again deselects it.
export function Sheet({ route, scheme, selected, onSelect }: Props) {
  const list = useRef<HTMLOListElement>(null);

  // A leg tapped on the map scrolls into view here. The list's first row
  // is Start, so leg i is row i + 1.
  useEffect(() => {
    if (selected === null) return;
    list.current?.children[selected + 1]?.scrollIntoView({ block: "nearest", behavior: "smooth" });
  }, [selected]);

  const spare = minutes(route.arrive, route.arrive_by);
  return (
    <section className="sheet">
      <header className="summary">
        <div className="times">
          {route.leave} → {route.arrive}
          <span className="duration">{minutes(route.leave, route.arrive)} min</span>
        </div>
        <div className="hint">
          Arrive by {route.arrive_by}
          {spare > 0 && spare <= 120 && ` · ${spare} min to spare`}
        </div>
        <ul className="facts">
          <li>🚶 {metres(route.walk_m)}</li>
          <li>🔁 {transfers(route.transfers)}</li>
          <li>💳 {fareText(route.fare)}</li>
        </ul>
      </header>
      <ol className="timeline" ref={list}>
        <li className="leg endpoint-row">
          <div>
            <span className="time">{route.leave}</span>
            <span className="rail" aria-hidden="true">
              <Pin kind="start" size={16} />
            </span>
            <span className="body">
              <span className="title">Start{route.from.name ? " at " + route.from.name : ""}</span>
            </span>
          </div>
        </li>
        {route.legs.map((leg, i) => {
          const c = colour(leg, scheme);
          const state = selected === null ? "" : selected === i ? " selected" : " dimmed";
          return (
            <li key={i} className={"leg " + leg.mode + state}>
              <button onClick={() => onSelect(selected === i ? null : i)} aria-pressed={selected === i}>
                <span className="time">{leg.start}</span>
                <span className="rail" aria-hidden="true">
                  <span className="dot" style={{ borderColor: c }} />
                  <span className="track" style={{ color: c }} />
                </span>
                <span className="body">
                  {leg.mode !== "walk" && (
                    <span className="badge" style={{ background: c, color: textColour(leg, scheme) }}>
                      {lineName(leg)}
                    </span>
                  )}
                  <span className="title">{title(leg)}</span>
                  <span className="detail">{detail(leg)}</span>
                </span>
              </button>
            </li>
          );
        })}
        <li className="leg endpoint-row">
          <div>
            <span className="time">{route.arrive}</span>
            <span className="rail" aria-hidden="true">
              <Pin kind="end" size={16} />
            </span>
            <span className="body">
              <span className="title">Arrive{route.to.name ? " at " + route.to.name : ""}</span>
            </span>
          </div>
        </li>
      </ol>
    </section>
  );
}
