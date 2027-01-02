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
const devLocalSrc = isProd ? "" : " http://localhost:* http://127.0.0.1:*";
const connectAllowed = [
  "'self'",
  devLocalSrc.trim(),
  gatewayOrigin,
  "https://api.razorpay.com",
  "https://lumberjack.razorpay.com",
  "https://api.cashfree.com",
  "https://sandbox.cashfree.com",
  "https://ipwho.is",
  "https://ipapi.co",
  "https://nominatim.openstreetmap.org",
  "https://api.postalpincode.in"
]
  .filter(Boolean)
  .join(" ");

const csp = [
  "default-src 'self'",
  `script-src 'self' 'unsafe-inline'${isProd ? "" : " 'unsafe-eval'"} https://checkout.razorpay.com https://sdk.cashfree.com`,
  "style-src 'self' 'unsafe-inline'",
  `img-src 'self' data: blob: https:${devLocalSrc}${extraOrigin}`,
  "font-src 'self' data:",
  `connect-src ${connectAllowed}`,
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
    const baseHeaders = [
      { key: "X-Content-Type-Options", value: "nosniff" },
      { key: "X-Frame-Options", value: "DENY" },
      { key: "X-Permitted-Cross-Domain-Policies", value: "none" },
      { key: "Referrer-Policy", value: "strict-origin-when-cross-origin" },
      { key: "Permissions-Policy", value: "camera=(), microphone=(), geolocation=(self)" },
      { key: "Content-Security-Policy", value: csp }
    ];
    if (isProd) {
      baseHeaders.push({ key: "Strict-Transport-Security", value: "max-age=31536000; includeSubDomains" });
    }
    return [
      {
        source: "/(.*)",
        headers: baseHeaders
      }
    ];
  }
};

export default nextConfig;
