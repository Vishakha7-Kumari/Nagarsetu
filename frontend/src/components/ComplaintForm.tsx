"use client";

import { useState } from "react";
import { ImagePlus, Loader2, Send, X } from "lucide-react";
import { createTicket } from "@/lib/api";
import WardMap from "./WardMap";

const SCENARIOS = [
  {
    label: "A · Warranty hit",
    description: "Deep pothole on Station Road near the railway station, two-wheelers are swerving to avoid it.",
    latitude: 30.89,
    longitude: 75.87,
  },
  {
    label: "B · Border dispute",
    description: "Exposed transformer wire hanging over an open drain near the Model Town border. Children walk past here.",
    latitude: 30.91,
    longitude: 75.85,
  },
  {
    label: "C · Heavy rain",
    description: "Clogged storm drain in Civil Lines, water is starting to back up onto the street.",
    latitude: 30.89,
    longitude: 75.83,
  },
  { label: "D · Spam", description: "lol blurry selfie with my friends at the party", latitude: 30.89, longitude: 75.81 },
];

const MAX_IMAGE_BYTES = 5 * 1024 * 1024;

export default function ComplaintForm({ onCreated }: { onCreated: (ticketId: string) => void }) {
  const [description, setDescription] = useState("");
  const [latitude, setLatitude] = useState("30.89");
  const [longitude, setLongitude] = useState("75.87");
  const [image, setImage] = useState<{ url: string; type: string } | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  function applyScenario(s: (typeof SCENARIOS)[number]) {
    setDescription(s.description);
    setLatitude(String(s.latitude));
    setLongitude(String(s.longitude));
    setImage(null);
    setError("");
  }

  function readImage(file: File | undefined) {
    if (!file) return;
    if (!["image/jpeg", "image/png", "image/webp"].includes(file.type) || file.size > MAX_IMAGE_BYTES) {
      setError("Use a JPEG, PNG or WebP image up to 5 MB.");
      return;
    }
    const reader = new FileReader();
    reader.onload = () => setImage({ url: String(reader.result), type: file.type });
    reader.readAsDataURL(file);
    setError("");
  }

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      const { ticket_id } = await createTicket({
        description,
        latitude: Number(latitude),
        longitude: Number(longitude),
        ...(image && { image_base64: image.url.split(",")[1], image_mime_type: image.type }),
      });
      onCreated(ticket_id);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not submit.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <form onSubmit={submit} className="card space-y-3">
      <h2 className="text-sm font-semibold">Report a problem</h2>
      <div className="flex flex-wrap gap-2">
        {SCENARIOS.map((s) => (
          <button
            key={s.label}
            type="button"
            onClick={() => applyScenario(s)}
            className="rounded-full border border-line px-3 py-1 text-xs hover:border-leaf hover:bg-leaf-soft"
          >
            {s.label}
          </button>
        ))}
      </div>
      <label className="block text-xs text-muted">
        Description
        <textarea
          required
          maxLength={4000}
          rows={4}
          value={description}
          onChange={(e) => setDescription(e.target.value)}
          placeholder="What is wrong, and where?"
          className="field mt-1 text-ink"
        />
      </label>
      <WardMap latitude={Number(latitude)} longitude={Number(longitude)}
        onPick={(lat, lon) => { setLatitude(lat); setLongitude(lon); }} />
      <div className="grid grid-cols-2 gap-2">
        <label className="text-xs text-muted">
          Latitude
          <input required type="number" step="any" min={-90} max={90} value={latitude}
            onChange={(e) => setLatitude(e.target.value)} className="field mt-1 font-mono text-ink" />
        </label>
        <label className="text-xs text-muted">
          Longitude
          <input required type="number" step="any" min={-180} max={180} value={longitude}
            onChange={(e) => setLongitude(e.target.value)} className="field mt-1 font-mono text-ink" />
        </label>
      </div>
      {image ? (
        <div className="relative">
          {/* A local data URL, so next/image has nothing to optimise. */}
          {/* eslint-disable-next-line @next/next/no-img-element */}
          <img src={image.url} alt="Selected evidence" className="max-h-40 w-full rounded-lg object-cover" />
          <button type="button" onClick={() => setImage(null)} aria-label="Remove image"
            className="absolute top-2 right-2 rounded-full bg-canvas/80 p-1">
            <X className="size-4" />
          </button>
        </div>
      ) : (
        <label className="flex cursor-pointer items-center justify-center gap-2 rounded-lg border border-dashed border-line py-3 text-xs text-muted focus-within:border-leaf hover:border-leaf">
          <ImagePlus className="size-4" aria-hidden /> Attach a photo (optional)
          <input type="file" accept="image/jpeg,image/png,image/webp" className="sr-only"
            onChange={(e) => readImage(e.target.files?.[0])} />
        </label>
      )}
      {error && <p role="alert" className="text-xs text-brick">{error}</p>}
      <button type="submit" disabled={busy}
        className="flex w-full items-center justify-center gap-2 rounded-lg bg-leaf py-2.5 text-sm font-semibold text-white hover:brightness-110 disabled:opacity-50">
        {busy ? <Loader2 className="size-4 animate-spin" aria-hidden /> : <Send className="size-4" aria-hidden />}
        Send my complaint
      </button>
    </form>
  );
}
