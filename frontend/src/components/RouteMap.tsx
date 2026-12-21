import { ControlPosition, Map, MapControl, Polyline, useMap, useMapsLibrary } from "@vis.gl/react-google-maps";
import { Fragment, useEffect, useMemo, useState } from "react";
import { badge, colour, textColour, type Scheme } from "../legs";
import { darkStyle, lightStyle } from "../mapStyles";
import type { Leg, Point, Route } from "../types";
import { placeLabels, type Label } from "../placement";
import { MapLabel } from "./MapLabel";
import { Pin } from "./Pin";

type LatLng = google.maps.LatLngLiteral;

type Props = {
  route: Route;
  scheme: Scheme;
  selected: number | null; // the leg tapped in the list or on the map
  onSelect: (leg: number | null) => void;
};

// Below this zoom a ride's intermediate stops crowd together, so they are
// hidden unless the ride is selected.
const stopsZoom = 14;

// fitPadding leaves room for the pins standing on points and the badges
// beside them.
const fitPadding = { top: 56, right: 72, bottom: 32, left: 40 };

export function RouteMap({ route, scheme, selected, onSelect }: Props) {
  const paths = useLegPaths(route);
  const [recentred, setRecentred] = useState(0);

  return (
    <Map
      className="map"
      defaultCenter={route.from}
      defaultZoom={14}
      disableDefaultUI
      clickableIcons={false}
      gestureHandling="greedy"
      styles={scheme === "dark" ? darkStyle : lightStyle}
      backgroundColor={scheme === "dark" ? "#1f2125" : "#f4f4f2"}
      onClick={() => onSelect(null)}
    >
      {paths && (
        <>
          {route.legs.map((leg, i) => (
            <LegLine
              key={i}
              leg={leg}
              path={paths[i]}
              scheme={scheme}
              state={selected === null ? "normal" : selected === i ? "selected" : "dimmed"}
              onClick={() => onSelect(i)}
            />
          ))}
          <Camera route={route} paths={paths} selected={selected} recentred={recentred} />
        </>
      )}
      <LegMarks route={route} scheme={scheme} selected={selected} onSelect={onSelect} />
      <MapControl position={ControlPosition.RIGHT_BOTTOM}>
        <button
          className="recentre"
          aria-label="Show the whole route"
          title="Show the whole route"
          onClick={() => {
            onSelect(null);
            setRecentred((n) => n + 1);
          }}
        >
          <svg viewBox="0 0 24 24" width="20" height="20" aria-hidden="true">
            <path
              fill="currentColor"
              d="M5 15H3v4a2 2 0 0 0 2 2h4v-2H5v-4zM5 5h4V3H5a2 2 0 0 0-2 2v4h2V5zm14-2h-4v2h4v4h2V5a2 2 0 0 0-2-2zm0 16h-4v2h4a2 2 0 0 0 2-2v-4h-2v4zM12 9a3 3 0 1 0 0 6 3 3 0 0 0 0-6z"
            />
          </svg>
        </button>
      </MapControl>
    </Map>
  );
}

// useLegPaths decodes each leg's line once the geometry library has loaded:
// Google's polylines, or else straight lines through its stops.
function useLegPaths(route: Route): LatLng[][] | null {
  const geometry = useMapsLibrary("geometry");
  return useMemo(() => {
    if (!geometry) return null;
    return route.legs.map((leg) =>
      leg.path?.length
        ? leg.path.flatMap((p) => geometry.encoding.decodePath(p).map((ll) => ll.toJSON()))
        : [leg.from, ...(leg.stops ?? []), leg.to].map(({ lat, lng }) => ({ lat, lng })),
    );
  }, [geometry, route]);
}

type LineState = "normal" | "selected" | "dimmed";

// LegLine draws a ride as its colour over a wider outline, so it stands out
// from the streets and from other lines; a walk is a row of dots.
function LegLine({ leg, path, scheme, state, onClick }: {
  leg: Leg;
  path: LatLng[];
  scheme: Scheme;
  state: LineState;
  onClick: () => void;
}) {
  const c = colour(leg, scheme);
  const outline = scheme === "dark" ? "#121316" : "#ffffff";
  const opacity = state === "dimmed" ? 0.3 : 1;
  const lift = state === "selected" ? 10 : 0;

  if (leg.mode === "walk") {
    return (
      <Polyline
        path={path}
        strokeOpacity={0}
        zIndex={1 + lift}
        onClick={onClick}
        icons={[{
          icon: {
            path: google.maps.SymbolPath.CIRCLE,
            fillColor: c,
            fillOpacity: opacity,
            strokeColor: outline,
            strokeOpacity: opacity,
            strokeWeight: 1,
            scale: state === "selected" ? 3.5 : 3,
          },
          offset: "0",
          repeat: "12px",
        }]}
      />
    );
  }
  const weight = state === "selected" ? 8 : 6;
  return (
    <>
      <Polyline path={path} strokeColor={outline} strokeOpacity={opacity} strokeWeight={weight + 4} zIndex={2 + lift} onClick={onClick} />
      <Polyline path={path} strokeColor={c} strokeOpacity={opacity} strokeWeight={weight} zIndex={3 + lift} onClick={onClick} />
    </>
  );
}

// LegMarks labels the route: pins at Start and End, a badge where each ride
// boards, a ring where it alights, and its stops in between. A badge that
// would cover another is left out until the map is zoomed in enough; its
// ring still marks the spot.
function LegMarks({ route, scheme, selected, onSelect }: Props) {
  const zoom = useZoom();
  const shown = useMemo(() => {
    // Start and End first, then the selected ride, then the rest in order.
    const rides = route.legs.flatMap((leg, i) => (leg.mode === "walk" ? [] : [i]));
    const order = selected === null ? rides : [selected, ...rides.filter((i) => i !== selected)];
    const labels: Label[] = [
      { at: route.from, side: "pin", always: true },
      { at: route.to, side: "pin", always: true },
      ...order.map((i): Label => ({ at: route.legs[i].from, side: "beside", text: badge(route.legs[i]), always: i === selected })),
    ];
    const fits = placeLabels(labels, zoom);
    return new Set(order.filter((_, k) => fits[k + 2]));
  }, [route, selected, zoom]);

  return (
    <>
      {route.legs.map((leg, i) => {
        if (leg.mode === "walk") return null;
        const c = colour(leg, scheme);
        const dimmed = selected !== null && selected !== i;
        const lift = selected === i ? 10 : 0;
        const showStops = selected === i || (selected === null && zoom >= stopsZoom);
        const cls = dimmed ? " dimmed" : "";
        return (
          <Fragment key={i}>
            {showStops &&
              (leg.stops ?? []).map((s, j) => (
                <MapLabel key={j} position={s} zIndex={1 + lift}>
                  <div className={"stop" + cls} style={{ borderColor: c }} title={s.name} />
                </MapLabel>
              ))}
            <MapLabel position={leg.to} zIndex={2 + lift}>
              <div className={"node" + cls} style={{ borderColor: c }} title={leg.to.name} />
            </MapLabel>
            <MapLabel position={leg.from} zIndex={3 + lift} onClick={() => onSelect(i)}>
              <div className={"node" + cls} style={{ borderColor: c }} title={leg.from.name} />
              {shown.has(i) && (
                <div className={"chip beside" + cls} style={{ background: c, color: textColour(leg, scheme) }} title={leg.from.name}>
                  {badge(leg)}
                </div>
              )}
            </MapLabel>
          </Fragment>
        );
      })}
      <Endpoint point={route.from} kind="start" />
      <Endpoint point={route.to} kind="end" />
    </>
  );
}

function Endpoint({ point, kind }: { point: Point; kind: "start" | "end" }) {
  return (
    <MapLabel position={point} zIndex={30}>
      <div className="endpoint" title={(kind === "start" ? "Start" : "End") + (point.name ? ": " + point.name : "")}>
        <Pin kind={kind} />
      </div>
    </MapLabel>
  );
}

// Camera fits the map to the whole route when it loads and each time
// recentred changes, and to a leg when it is selected. Deselecting leaves
// the map where it is.
function Camera({ route, paths, selected, recentred }: {
  route: Route;
  paths: LatLng[][];
  selected: number | null;
  recentred: number;
}) {
  const map = useMap();
  useEffect(() => {
    if (map) fit(map, [route.from, route.to, ...paths.flat()]);
  }, [map, route, paths, recentred]);
  useEffect(() => {
    if (map && selected !== null) fit(map, paths[selected] ?? []);
  }, [map, paths, selected]);
  return null;
}

function fit(map: google.maps.Map, points: LatLng[]) {
  if (!points.length) return;
  const b = new google.maps.LatLngBounds();
  points.forEach((p) => b.extend(p));
  map.fitBounds(b, fitPadding);
}

function useZoom(): number {
  const map = useMap();
  const [zoom, setZoom] = useState(14);
  useEffect(() => {
    if (!map) return;
    const update = () => setZoom(map.getZoom() ?? 14);
    update();
    const l = map.addListener("zoom_changed", update);
    return () => l.remove();
  }, [map]);
  return zoom;
}
