import Box from "@mui/material/Box";
import Chip from "@mui/material/Chip";
import List from "@mui/material/List";
import ListItem from "@mui/material/ListItem";
import ListItemButton from "@mui/material/ListItemButton";
import Paper from "@mui/material/Paper";
import Typography from "@mui/material/Typography";
import { useEffect, useRef, type ReactNode } from "react";
import { colour, detail, fareText, lineName, metres, minutes, textColour, title, transfers, type Scheme } from "../legs";
import type { Leg, Route } from "../types";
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
    <Paper
      component="section"
      square
      elevation={0}
      sx={{
        // It must not cover any of the map: Google's logo and its
        // attribution, at the map's bottom corners, stay in view.
        position: "relative",
        zIndex: 1,
        maxHeight: "45%",
        overflowY: "auto",
        p: "16px 16px calc(12px + env(safe-area-inset-bottom))",
        boxShadow: "0 -2px 12px rgba(0, 0, 0, 0.12)",
      }}
    >
      <Box component="header" sx={{ mb: "12px" }}>
        <Typography component="div" sx={{ fontSize: "20px", fontWeight: 700, fontVariantNumeric: "tabular-nums" }}>
          {route.leave} → {route.arrive}
          <Typography component="span" color="text.secondary" sx={{ ml: "8px", fontWeight: 500 }}>
            {minutes(route.leave, route.arrive)} min
          </Typography>
        </Typography>
        <Typography color="text.secondary" sx={{ fontSize: "14px" }}>
          Arrive by {route.arrive_by}
          {spare > 0 && spare <= 120 && ` · ${spare} min to spare`}
        </Typography>
        <Box component="ul" sx={{ display: "flex", flexWrap: "wrap", gap: "6px", m: "10px 0 0", p: 0, listStyle: "none" }}>
          {[`🚶 ${metres(route.walk_m)}`, `🔁 ${transfers(route.transfers)}`, `💳 ${fareText(route.fare)}`].map((fact) => (
            <li key={fact}>
              <Chip size="small" label={fact} sx={{ fontWeight: 500 }} />
            </li>
          ))}
        </Box>
      </Box>
      <List component="ol" ref={list} disablePadding>
        <EndpointRow kind="start" time={route.leave}>
          Start{route.from.name ? " at " + route.from.name : ""}
        </EndpointRow>
        {route.legs.map((leg, i) => (
          <LegRow
            key={i}
            leg={leg}
            scheme={scheme}
            selected={selected === i}
            dimmed={selected !== null && selected !== i}
            onClick={() => onSelect(selected === i ? null : i)}
          />
        ))}
        <EndpointRow kind="end" time={route.arrive}>
          Arrive{route.to.name ? " at " + route.to.name : ""}
        </EndpointRow>
      </List>
    </Paper>
  );
}

// row lays out a timeline row: its time, its rail, and what happens.
const row = {
  display: "grid",
  gridTemplateColumns: "3em 16px 1fr",
  columnGap: "10px",
  alignItems: "stretch",
  width: "100%",
  p: "0 6px",
  borderRadius: "10px",
};

function LegRow({ leg, scheme, selected, dimmed, onClick }: {
  leg: Leg;
  scheme: Scheme;
  selected: boolean;
  dimmed: boolean;
  onClick: () => void;
}) {
  const c = colour(leg, scheme);
  return (
    <ListItem disablePadding>
      <ListItemButton
        selected={selected}
        aria-pressed={selected}
        onClick={onClick}
        sx={{ ...row, opacity: dimmed ? 0.5 : 1, transition: "background-color 0.15s, opacity 0.15s" }}
      >
        <Time>{leg.start}</Time>
        {/* The leg's dot, and its track down to the next leg's. */}
        <Box component="span" aria-hidden="true" sx={{ display: "flex", flexDirection: "column", alignItems: "center" }}>
          <Box
            component="span"
            sx={{
              flex: "none",
              width: "14px",
              height: "14px",
              mt: "4px",
              border: "3px solid",
              borderColor: c,
              borderRadius: "50%",
              bgcolor: "background.paper",
            }}
          />
          <Box
            component="span"
            sx={{
              flex: 1,
              m: "2px 0",
              color: c,
              ...(leg.mode === "walk"
                ? { width: 0, borderLeft: "4px dotted currentColor" }
                : { width: "4px", borderRadius: "2px", bgcolor: "currentColor" }),
            }}
          />
        </Box>
        <Box component="span" sx={{ p: "2px 0 16px", minWidth: 0 }}>
          {leg.mode !== "walk" && (
            <Chip
              component="span"
              size="small"
              label={lineName(leg)}
              sx={{
                height: "20px",
                mb: "3px",
                borderRadius: "5px",
                bgcolor: c,
                color: textColour(leg, scheme),
                fontSize: "12px",
                fontWeight: 700,
                letterSpacing: "0.02em",
                "& .MuiChip-label": { px: "6px" },
              }}
            />
          )}
          <Typography component="span" sx={{ display: "block", fontWeight: 600 }}>
            {title(leg)}
          </Typography>
          <Typography component="span" variant="body2" color="text.secondary" sx={{ display: "block" }}>
            {detail(leg)}
          </Typography>
        </Box>
      </ListItemButton>
    </ListItem>
  );
}

function EndpointRow({ kind, time, children }: { kind: "start" | "end"; time: string; children: ReactNode }) {
  return (
    <ListItem disablePadding>
      <Box sx={row}>
        <Time>{time}</Time>
        <Box component="span" aria-hidden="true" sx={{ display: "flex", justifyContent: "center", pt: "2px" }}>
          <Pin kind={kind} size={16} />
        </Box>
        <Typography component="span" sx={{ p: kind === "start" ? "2px 0 10px" : "2px 0 4px", fontWeight: 600 }}>
          {children}
        </Typography>
      </Box>
    </ListItem>
  );
}

function Time({ children }: { children: ReactNode }) {
  return (
    <Typography component="span" color="text.secondary" sx={{ pt: "2px", fontVariantNumeric: "tabular-nums" }}>
      {children}
    </Typography>
  );
}
