import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";

const __dirname = dirname(fileURLToPath(import.meta.url));

/** @type {import('next').NextConfig} */
const isProd = process.env.NODE_ENV === "production";
let gatewayOrigin = "";
try {
  const rawGw = (process.env.NEXT_PUBLIC_GATEWAY_URL || "").trim().replace(/^['"]+|['"]+$/g, "");
  if (rawGw) gatewayOrigin = new URL(rawGw).origin;
} catch {
  gatewayOrigin = "";
}
const extraOrigin = gatewayOrigin ? ` ${gatewayOrigin}` : "";
const csp = [
  "default-src 'self'",
  `script-src 'self' 'unsafe-inline'${isProd ? "" : " 'unsafe-eval'"} https://checkout.razorpay.com https://sdk.cashfree.com`,
  "style-src 'self' 'unsafe-inline'",
  `img-src 'self' data: blob: https: http://localhost:* http://127.0.0.1:*${extraOrigin}`,
  "font-src 'self' data:",
  `connect-src 'self' http://localhost:* http://127.0.0.1:* https:${extraOrigin}`,
  "frame-src https://api.razorpay.com https://checkout.razorpay.com https://sdk.cashfree.com https://sandbox.cashfree.com https://payments.cashfree.com",
  "object-src 'none'",
  "base-uri 'self'",
  "frame-ancestors 'none'"
].join("; ");

const nextConfig = {
  output: "standalone",
  outputFileTracingRoot: join(__dirname, "../.."),
  transpilePackages: ["@khata/shared-types", "@khata/theme-tokens", "@khata/api-client"],
  async headers() {
    return [
      {
        source: "/(.*)",
        headers: [
          { key: "X-Content-Type-Options", value: "nosniff" },
          { key: "X-Frame-Options", value: "DENY" },
          { key: "Referrer-Policy", value: "strict-origin-when-cross-origin" },
          { key: "Permissions-Policy", value: "camera=(), microphone=(), geolocation=(self)" },
          { key: "Content-Security-Policy", value: csp }
        ]
      }
    ];
  }
};

export default nextConfig;
