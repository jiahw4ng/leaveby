import { useEffect, useRef } from "react";
import { badge, colour, detail, minutes, title, type Scheme } from "../legs";
import type { Route } from "../types";

type Props = {
  route: Route;
  scheme: Scheme;
  selected: number | null;
  onSelect: (leg: number | null) => void;
};

// Sheet is the panel under the map: the trip at a glance, then its legs as
// a timeline. Tapping a leg selects it on the map; tapping it again
// deselects it.
export function Sheet({ route, scheme, selected, onSelect }: Props) {
  const list = useRef<HTMLOListElement>(null);

  // A leg tapped on the map scrolls into view here.
  useEffect(() => {
    if (selected === null) return;
    list.current?.children[selected]?.scrollIntoView({ block: "nearest", behavior: "smooth" });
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
      </header>
      <ol className="timeline" ref={list}>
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
                    <span className="badge" style={{ background: c }}>
                      {badge(leg)}
                    </span>
                  )}
                  <span className="title">{title(leg)}</span>
                  <span className="detail">{detail(leg)}</span>
                </span>
              </button>
            </li>
          );
        })}
        <li className="leg arrive">
          <div>
            <span className="time">{route.arrive}</span>
            <span className="rail" aria-hidden="true">
              <span className="dot end" />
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
