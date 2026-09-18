import type { NextConfig } from "next";

// Static export: `npm run build` writes ./out, which the Go backend serves on its own port.
// During development run `npm run dev` (port 3000) with NEXT_PUBLIC_BACKEND_URL=http://localhost:3040.
const nextConfig: NextConfig = {
  output: "export",
  reactStrictMode: true,
  images: { unoptimized: true },
};

export default nextConfig;
