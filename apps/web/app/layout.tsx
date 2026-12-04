import type { Metadata } from "next";
import "./globals.css";

export const metadata: Metadata = { title: "MU AI Builders Hackathon 2026" };

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="en">
      <body>{children}</body>
    </html>
  );
}
