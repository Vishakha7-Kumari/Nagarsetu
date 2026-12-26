import type { Department, Ticket } from "./types";

export const API_URL = process.env.NEXT_PUBLIC_API_URL ?? "http://127.0.0.1:8080";

async function request<T>(path: string, body?: unknown): Promise<T> {
  const res = await fetch(`${API_URL}${path}`, {
    cache: "no-store",
    ...(body !== undefined && {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }),
  });
  const json = await res.json().catch(() => null);
  if (!res.ok) throw new Error(json?.error ?? `Request failed (${res.status})`);
  return json as T;
}

export interface NewTicket {
  description: string;
  latitude: number;
  longitude: number;
  image_base64?: string;
  image_mime_type?: string;
}

export const getHealth = () => request<{ status: string; llm_mode: "gemini" | "offline" }>("/api/health");
export const listTickets = () => request<Ticket[]>("/api/tickets");
export const createTicket = (t: NewTicket) => request<{ ticket_id: string }>("/api/tickets", t);
export const decide = (id: string, approved: boolean, overrideDept?: Department) =>
  request<{ ticket_id: string }>(`/api/tickets/${encodeURIComponent(id)}/decision`, {
    approved,
    override_dept: overrideDept,
  });

export const rupees = (n: number) => `₹${n.toLocaleString("en-IN")}`;
