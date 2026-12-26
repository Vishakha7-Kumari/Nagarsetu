import type { Metadata } from "next";
import { TelemetryHeader, TelemetryProvider } from "@/components/Telemetry";
import "./globals.css";

export const metadata: Metadata = {
  title: "NagarSetu // Civic Swarm OS",
  description: "Follow a civic complaint from report to repair crew",
};

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="en">
      <body className="min-h-screen antialiased">
        <TelemetryProvider>
          <TelemetryHeader />
          {children}
        </TelemetryProvider>
      </body>
    </html>
  );
}
