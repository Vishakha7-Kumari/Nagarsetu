"use client";

import { MapPin } from "lucide-react";

// The demo city's 2 x 4 ward grid (see backend/internal/store/seed.go), listed
// north row first so the map reads the right way up.
const WARDS = [
  { id: 5, name: "Industrial Area", row: 1, col: 0 },
  { id: 6, name: "BRS Nagar", row: 1, col: 1 },
  { id: 7, name: "Model Town Border", row: 1, col: 2 },
  { id: 8, name: "Focal Point", row: 1, col: 3 },
  { id: 1, name: "Old City", row: 0, col: 0 },
  { id: 2, name: "Civil Lines", row: 0, col: 1 },
  { id: 3, name: "Sarabha Nagar", row: 0, col: 2 },
  { id: 4, name: "Station Road", row: 0, col: 3 },
];

const SOUTH = 30.88;
const WEST = 75.8;
const SIZE = 0.02;

export default function WardMap({ latitude, longitude, onPick }: {
  latitude: number;
  longitude: number;
  onPick: (latitude: string, longitude: string) => void;
}) {
  const x = (longitude - WEST) / (SIZE * 4);
  const y = (latitude - SOUTH) / (SIZE * 2);
  const inside = x >= 0 && x < 1 && y >= 0 && y < 1;

  // A mouse click drops the pin where you clicked; the keyboard picks the centre.
  function pick(e: React.MouseEvent<HTMLButtonElement>, row: number, col: number) {
    let dx = 0.5;
    let dy = 0.5;
    if (e.detail > 0) {
      const box = e.currentTarget.getBoundingClientRect();
      dx = Math.min(Math.max((e.clientX - box.left) / box.width, 0.02), 0.98);
      dy = Math.min(Math.max(1 - (e.clientY - box.top) / box.height, 0.02), 0.98);
    }
    onPick((SOUTH + (row + dy) * SIZE).toFixed(4), (WEST + (col + dx) * SIZE).toFixed(4));
  }

  return (
    <fieldset>
      <legend className="mb-1 text-xs text-muted">Where is it? Click the map to drop a pin</legend>
      <div className="relative grid grid-cols-4 gap-1 rounded-xl bg-line/50 p-1">
        {WARDS.map((w) => {
          const selected = inside && Math.floor(x * 4) === w.col && Math.floor(y * 2) === w.row;
          return (
            <button key={w.id} type="button" aria-pressed={selected} aria-label={`Ward ${w.id}, ${w.name}`}
              onClick={(e) => pick(e, w.row, w.col)}
              className={`h-16 cursor-crosshair rounded-lg border p-1 text-left align-top text-[10px] leading-tight transition-colors ${
                selected ? "border-leaf bg-leaf-soft" : "border-transparent bg-surface hover:bg-marigold-soft"
              }`}>
              <span className="block font-semibold">{w.id}</span>
              <span className="text-muted">{w.name}</span>
            </button>
          );
        })}
        {inside && (
          <span className="pointer-events-none absolute inset-1">
            <MapPin aria-hidden className="absolute size-6 -translate-x-1/2 -translate-y-full fill-brick text-white drop-shadow transition-all duration-300"
              style={{ left: `${x * 100}%`, top: `${(1 - y) * 100}%` }} />
          </span>
        )}
      </div>
      {!inside && <p className="mt-1 text-xs text-brick">These coordinates are outside the covered wards.</p>}
    </fieldset>
  );
}
