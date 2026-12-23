import { tg } from "./telegram";
import type { Route } from "./types";

// fetchRoute asks the bot for the route in the message the Map button was
// on, sending Telegram's signed launch data so the bot knows whose it is.
// Its errors are messages to show the user.
export async function fetchRoute(): Promise<Route> {
  if (!tg || !tg.initData) {
    throw new Error("Open this map from the 🗺 Map button in the LeaveBy chat.");
  }
  const m = new URLSearchParams(location.search).get("m") ?? "";
  const res = await fetch("api/route?m=" + encodeURIComponent(m), {
    headers: { Authorization: "tma " + tg.initData },
  });
  if (res.status === 404) throw new Error("This route is no longer shown in the chat. Plan again with /start.");
  if (res.status === 401) throw new Error("This map has expired. Close it and tap 🗺 Map again.");
  if (!res.ok) throw new Error("Something went wrong. Please try again later.");
  return res.json();
}

// mapsKey is the Maps JavaScript API key, which the bot writes into the
// page.
export function mapsKey(): string {
  return document.querySelector<HTMLMetaElement>('meta[name="maps-key"]')?.content ?? "";
}
