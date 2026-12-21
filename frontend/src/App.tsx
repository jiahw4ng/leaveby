import { APIProvider } from "@vis.gl/react-google-maps";
import { useEffect, useState } from "react";
import { fetchRoute, mapsKey } from "./api";
import { RouteMap } from "./components/RouteMap";
import { Sheet } from "./components/Sheet";
import type { Scheme } from "./legs";
import { tg } from "./telegram";
import type { Route } from "./types";

declare global {
  interface Window {
    gm_authFailure?: () => void; // Google calls it when the key is refused
  }
}

const mapFailed = "The map could not load. Please try again later.";

type State = { route: Route } | { error: string } | null;

export function App() {
  const [state, setState] = useState<State>(null);
  const [selected, setSelected] = useState<number | null>(null);
  const scheme = useScheme();

  useEffect(() => {
    fetchRoute().then(
      (route) => setState({ route }),
      (err: Error) => setState({ error: err.message }),
    );
    window.gm_authFailure = () => setState({ error: mapFailed });
  }, []);

  // The provider starts loading the Maps API at once, while the route is
  // still being fetched.
  return (
    <APIProvider apiKey={mapsKey()} libraries={["geometry"]} onError={() => setState({ error: mapFailed })}>
      {state === null ? (
        <p className="message">Loading the route…</p>
      ) : "error" in state ? (
        <p className="message">{state.error}</p>
      ) : (
        <>
          <RouteMap route={state.route} scheme={scheme} selected={selected} onSelect={setSelected} />
          <Sheet route={state.route} scheme={scheme} selected={selected} onSelect={setSelected} />
        </>
      )}
    </APIProvider>
  );
}

// useScheme follows Telegram's light or dark theme, or the system's outside
// Telegram.
function useScheme(): Scheme {
  const read = (): Scheme =>
    tg?.colorScheme ?? (matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light");
  const [scheme, setScheme] = useState(read);
  useEffect(() => {
    const update = () => setScheme(read());
    const app = tg;
    if (app) {
      app.onEvent("themeChanged", update);
      return () => app.offEvent("themeChanged", update);
    }
    const mq = matchMedia("(prefers-color-scheme: dark)");
    mq.addEventListener("change", update);
    return () => mq.removeEventListener("change", update);
  }, []);
  useEffect(() => {
    document.documentElement.dataset.scheme = scheme;
  }, [scheme]);
  return scheme;
}
