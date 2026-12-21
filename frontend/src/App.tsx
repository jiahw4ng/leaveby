import CircularProgress from "@mui/material/CircularProgress";
import CssBaseline from "@mui/material/CssBaseline";
import Stack from "@mui/material/Stack";
import { ThemeProvider, type Theme } from "@mui/material/styles";
import Typography from "@mui/material/Typography";
import { APIProvider } from "@vis.gl/react-google-maps";
import { useEffect, useMemo, useState, type ReactNode } from "react";
import { fetchRoute, mapsKey } from "./api";
import { RouteMap } from "./components/RouteMap";
import { Sheet } from "./components/Sheet";
import type { Scheme } from "./legs";
import { tg, type ThemeParams } from "./telegram";
import { makeTheme } from "./theme";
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
  const { scheme, theme } = useTelegramTheme();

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
    <ThemeProvider theme={theme}>
      <CssBaseline enableColorScheme />
      <APIProvider apiKey={mapsKey()} libraries={["geometry"]} onError={() => setState({ error: mapFailed })}>
        {state === null ? (
          <Status loading>Loading the route…</Status>
        ) : "error" in state ? (
          <Status>{state.error}</Status>
        ) : (
          <>
            <RouteMap route={state.route} scheme={scheme} selected={selected} onSelect={setSelected} />
            <Sheet route={state.route} scheme={scheme} selected={selected} onSelect={setSelected} />
          </>
        )}
      </APIProvider>
    </ThemeProvider>
  );
}

// Status fills the page with a message while there is no map to show.
function Status({ loading = false, children }: { loading?: boolean; children: ReactNode }) {
  return (
    <Stack sx={{ alignItems: "center", gap: "16px", p: "32px 16px", textAlign: "center" }}>
      {loading && <CircularProgress size={28} />}
      <Typography color="text.secondary">{children}</Typography>
    </Stack>
  );
}

// useTelegramTheme follows Telegram's theme: light or dark, and the user's
// colours. Outside Telegram it follows the system's light or dark.
function useTelegramTheme(): { scheme: Scheme; theme: Theme } {
  const read = (): { scheme: Scheme; params: ThemeParams } => ({
    scheme: tg?.colorScheme ?? (matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light"),
    params: { ...tg?.themeParams },
  });
  const [{ scheme, params }, setState] = useState(read);
  useEffect(() => {
    const update = () => setState(read());
    const app = tg;
    if (app) {
      app.onEvent("themeChanged", update);
      return () => app.offEvent("themeChanged", update);
    }
    const mq = matchMedia("(prefers-color-scheme: dark)");
    mq.addEventListener("change", update);
    return () => mq.removeEventListener("change", update);
  }, []);
  const theme = useMemo(() => makeTheme(scheme, params), [scheme, params]);
  return { scheme, theme };
}
