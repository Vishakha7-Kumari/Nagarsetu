import type { Metadata } from "next";
import { TelemetryHeader, TelemetryProvider } from "@/components/Telemetry";
import "./globals.css";

export const metadata: Metadata = {
  title: "NagarSetu // Civic Swarm OS",
  description: "Multi-agent civic grievance triage",
};

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="en" className="dark">
      <body className="min-h-screen text-slate-200 antialiased">
        <TelemetryProvider>
          <TelemetryHeader />
          {children}
        </TelemetryProvider>
      </body>
    </html>
  );
}
