// Map styles that keep the route the brightest thing on the map: no shops
// or Google's own transit icons (the map draws its own stops), softer
// colours, and quieter labels. Styles set here need no map ID; with a map
// ID, Google ignores them and uses the ID's cloud styling instead.

type Style = google.maps.MapTypeStyle;

const hidden = [{ visibility: "off" }];

// What both schemes hide.
const quiet: Style[] = [
  { featureType: "poi", elementType: "labels.icon", stylers: hidden },
  { featureType: "poi.business", stylers: hidden },
  { featureType: "poi.attraction", elementType: "labels", stylers: hidden },
  { featureType: "transit.station", stylers: hidden },
  { featureType: "road", elementType: "labels.icon", stylers: hidden },
  { featureType: "road.local", elementType: "labels", stylers: [{ visibility: "simplified" }] },
];

export const lightStyle: Style[] = [
  ...quiet,
  { elementType: "geometry", stylers: [{ color: "#f4f4f2" }] },
  { elementType: "labels.text.fill", stylers: [{ color: "#70757a" }] },
  { elementType: "labels.text.stroke", stylers: [{ color: "#ffffff" }, { weight: 3 }] },
  { featureType: "administrative", elementType: "geometry.stroke", stylers: [{ color: "#d6d6d6" }] },
  { featureType: "poi.park", elementType: "geometry", stylers: [{ color: "#dcebd6" }] },
  { featureType: "poi.park", elementType: "labels.text.fill", stylers: [{ color: "#7a9a72" }] },
  { featureType: "road", elementType: "geometry", stylers: [{ color: "#ffffff" }] },
  { featureType: "road", elementType: "geometry.stroke", stylers: [{ color: "#e6e6e6" }] },
  { featureType: "road.highway", elementType: "geometry", stylers: [{ color: "#eceae6" }] },
  { featureType: "road.highway", elementType: "geometry.stroke", stylers: [{ color: "#dcdad5" }] },
  { featureType: "transit.line", elementType: "geometry", stylers: [{ color: "#dadada" }] },
  { featureType: "water", elementType: "geometry", stylers: [{ color: "#c8dcef" }] },
  { featureType: "water", elementType: "labels.text.fill", stylers: [{ color: "#7c9cc0" }] },
];

export const darkStyle: Style[] = [
  ...quiet,
  { elementType: "geometry", stylers: [{ color: "#1f2125" }] },
  { elementType: "labels.text.fill", stylers: [{ color: "#8a8f98" }] },
  { elementType: "labels.text.stroke", stylers: [{ color: "#1f2125" }, { weight: 3 }] },
  { featureType: "administrative", elementType: "geometry.stroke", stylers: [{ color: "#3a3d42" }] },
  { featureType: "poi.park", elementType: "geometry", stylers: [{ color: "#1d2a22" }] },
  { featureType: "poi.park", elementType: "labels.text.fill", stylers: [{ color: "#5f7a63" }] },
  { featureType: "road", elementType: "geometry", stylers: [{ color: "#2c2f34" }] },
  { featureType: "road", elementType: "geometry.stroke", stylers: [{ color: "#24262a" }] },
  { featureType: "road.highway", elementType: "geometry", stylers: [{ color: "#3a3d42" }] },
  { featureType: "road.highway", elementType: "geometry.stroke", stylers: [{ color: "#2c2f34" }] },
  { featureType: "transit.line", elementType: "geometry", stylers: [{ color: "#33363b" }] },
  { featureType: "water", elementType: "geometry", stylers: [{ color: "#0f1a2a" }] },
  { featureType: "water", elementType: "labels.text.fill", stylers: [{ color: "#4b6587" }] },
];
