import "./styles.css";
import { connection } from "next/server";
import { demoMode } from "./server/upstream";
import { AuthProvider } from "./auth";
import { Shell } from "./shell";

export const metadata = { title: "Uzip", description: "Multi-tenant URL analytics" };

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
