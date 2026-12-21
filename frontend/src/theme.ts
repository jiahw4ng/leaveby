import { createTheme, type Theme } from "@mui/material/styles";
import type { Scheme } from "./legs";
import type { ThemeParams } from "./telegram";

// The colours to use where Telegram gives none, as outside Telegram.
const fallback = {
  light: { bg: "#ffffff", text: "#1f1f1f", hint: "#6b6b6b", sheet: "#f3f3f3", button: "#2481cc", buttonText: "#ffffff" },
  dark: { bg: "#17181a", text: "#e8eaed", hint: "#9aa0a6", sheet: "#202124", button: "#2ea6ff", buttonText: "#ffffff" },
};

export const font = '-apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif';

// makeTheme is the MUI theme in the user's Telegram colours: the page's
// background is Telegram's, the sheet (paper) its secondary background,
// and the accent its button colour.
export function makeTheme(scheme: Scheme, p: ThemeParams): Theme {
  const f = fallback[scheme];
  return createTheme({
    palette: {
      mode: scheme,
      primary: { main: p.button_color ?? f.button, contrastText: p.button_text_color ?? f.buttonText },
      background: { default: p.bg_color ?? f.bg, paper: p.secondary_bg_color ?? f.sheet },
      text: { primary: p.text_color ?? f.text, secondary: p.hint_color ?? f.hint },
    },
    typography: {
      fontFamily: font,
      body1: { fontSize: "15px", lineHeight: 1.4 },
      body2: { fontSize: "13px", lineHeight: 1.4 },
    },
    components: {
      // The map fills the screen down to the sheet.
      MuiCssBaseline: {
        styleOverrides: {
          "html, body, #root": { height: "100%" },
          "#root": { display: "flex", flexDirection: "column" },
        },
      },
      // Dark paper is otherwise lightened by its elevation, away from
      // Telegram's colour.
      MuiPaper: { styleOverrides: { root: { backgroundImage: "none" } } },
    },
  });
}
