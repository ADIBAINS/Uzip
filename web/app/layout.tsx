import "./styles.css";
import type { Metadata, Viewport } from "next";
import { connection } from "next/server";
import { demoMode } from "./server/upstream";
import { AuthProvider } from "./auth";
import { Shell } from "./shell";

export const viewport: Viewport = {
  viewportFit: "cover",
  themeColor: "#000000",
};

const description = "Shorten links, share QR codes and track clicks in one workspace.";
export async function generateMetadata(): Promise<Metadata> {
  await connection();
  return {
    metadataBase: new URL(process.env.UZIP_DASHBOARD_ORIGIN || "http://localhost:3000"),
    title: "Uzip",
    applicationName: "Uzip",
    description,
    appleWebApp: { capable: true, title: "Uzip", statusBarStyle: "black" },
    icons: {
      icon: { url: "/link-64.png", type: "image/png", sizes: "64x64" },
      apple: { url: "/link-180.png", type: "image/png", sizes: "180x180" },
    },
    openGraph: {
      title: "Uzip", description, type: "website",
      images: [{ url: "/preview.jpg", width: 1200, height: 630, alt: "Uzip — Short links. Clear signals." }],
    },
    twitter: { card: "summary_large_image", title: "Uzip", description, images: ["/preview.jpg"] },
  };
}

export default async function RootLayout({ children }: Readonly<{ children: React.ReactNode }>) {
  await connection();
  return (
    <html lang="en">
      <body>
        <AuthProvider demo={demoMode} redirectURL={process.env.REDIRECT_BASE_URL || "http://localhost:8081"}><Shell>{children}</Shell></AuthProvider>
      </body>
    </html>
  );
}
