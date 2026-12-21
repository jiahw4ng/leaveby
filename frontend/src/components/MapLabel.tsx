import { useMap } from "@vis.gl/react-google-maps";
import { useEffect, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import type { Point } from "../types";

type Props = {
  position: Point;
  zIndex?: number;
  // onClick makes the label tappable; a label without one lets taps and
  // drags through to the map.
  onClick?: () => void;
  children: ReactNode;
};

// MapLabel draws HTML at a point on the map. It is an OverlayView, which,
// unlike an AdvancedMarker, needs no map ID. Its children are placed
// relative to the point, which is the label's top-left corner.
export function MapLabel({ position, zIndex = 0, onClick, children }: Props) {
  const map = useMap();
  const [el] = useState(() => {
    const div = document.createElement("div");
    div.className = "map-label";
    return div;
  });

  useEffect(() => {
    el.style.zIndex = String(zIndex);
  }, [el, zIndex]);

  useEffect(() => {
    if (!onClick) return;
    el.classList.add("tappable");
    el.addEventListener("click", onClick);
    return () => {
      el.classList.remove("tappable");
      el.removeEventListener("click", onClick);
    };
  }, [el, onClick]);

  useEffect(() => {
    if (!map) return;
    const o = new google.maps.OverlayView();
    o.onAdd = () => {
      google.maps.OverlayView.preventMapHitsAndGesturesFrom(el);
      o.getPanes()?.overlayMouseTarget.appendChild(el);
    };
    o.draw = () => {
      const p = o.getProjection().fromLatLngToDivPixel(new google.maps.LatLng(position.lat, position.lng));
      if (!p) return;
      el.style.left = p.x + "px";
      el.style.top = p.y + "px";
    };
    o.onRemove = () => el.remove();
    o.setMap(map);
    return () => o.setMap(null);
  }, [map, el, position.lat, position.lng]);

  return createPortal(children, el);
}
